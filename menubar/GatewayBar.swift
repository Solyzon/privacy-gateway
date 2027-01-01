import SwiftUI

struct Hour: Decodable, Identifiable {
    let hour, requests, errors: Int
    var id: Int { hour }
}

struct Failure: Decodable, Identifiable {
    let at: String
    let status: Int
    let error: String
    var id: String { at }

    var recent: Bool {
        let parser = ISO8601DateFormatter()
        parser.formatOptions.insert(.withFractionalSeconds)
        let date = parser.date(from: at) ?? ISO8601DateFormatter().date(from: at)
        return date.map { $0.timeIntervalSinceNow > -900 } ?? false
    }
}

struct Endpoint: Decodable, Identifiable {
    let address: String
    let requests: Int
    var id: String { address }
}

struct Account: Decodable, Identifiable {
    let id: String
    let email: String?
    let requests, activeSessions: Int
    let costUsd, quota5h, quota7d: Double?
    let reset5h, reset7d: Double?
    let pace5h, pace7d, full5h, full7d: Double?

    enum CodingKeys: String, CodingKey {
        case id, email, requests, activeSessions = "active_sessions", costUsd = "cost_usd"
        case quota5h = "quota_5h", quota7d = "quota_7d", reset5h = "reset_5h", reset7d = "reset_7d"
        case pace5h = "pace_5h", pace7d = "pace_7d", full5h = "full_5h", full7d = "full_7d"
    }

    var name: String { email ?? "compte \(id.prefix(8))" }
}

struct KindCount: Decodable {
    let kind: String
    let count: Int
}

struct Stats: Decodable {
    let requests, errors, sessions, activeSessions, firstByteMs, connectMs: Int
    let inputTokens, outputTokens: Int
    let requestsPerMinute, tokensPerSecond: Double
    let costUsd, costAtMidnightUsd: Double?
    let accounts: [Account]
    let masked, visible: [KindCount]
    let maskMs: Double
    let hours: [Hour]
    let lastErrors: [Failure]
    let endpoints: [Endpoint]

    enum CodingKeys: String, CodingKey {
        case requests, errors, sessions, hours, endpoints, accounts, masked, visible
        case activeSessions = "active_sessions", firstByteMs = "first_byte_ms", connectMs = "connect_ms"
        case inputTokens = "input_tokens", outputTokens = "output_tokens"
        case requestsPerMinute = "requests_per_minute", tokensPerSecond = "tokens_per_second"
        case costUsd = "cost_usd", costAtMidnightUsd = "cost_at_midnight_usd"
        case lastErrors = "last_errors", maskMs = "mask_ms"
    }
}

struct Transition: Decodable, Equatable {
    let kind, phase, version: String

    var title: String { kind == "update" ? "Mise à jour" : "Redémarrage" }
    var detail: String {
        switch phase {
        case "relay": "Les requêtes en cours se terminent"
        case "switch": "Le service redémarre"
        case "check": "Dernières vérifications"
        default: "Retour à la version précédente"
        }
    }
}

struct Status: Decodable {
    let version, url: String
    let running, healthy, claude: Bool
    let update: Transition?
}

let statusEvery: TimeInterval = 300
let stoppedEvery: TimeInterval = 30
let stoppedAfter = 3
let doubtfulAfter = 6
let userHome = FileManager.default.homeDirectoryForCurrentUser
let gatewayBinary = userHome.appendingPathComponent(".solyzon/privacy-gateway/bin/privacy-gateway")
let transitionFile = userHome.appendingPathComponent(".solyzon/privacy-gateway/transition.json")

@discardableResult
func gateway(_ arguments: String...) async -> (status: Int32, output: Data) {
    await withCheckedContinuation { done in
        DispatchQueue.global(qos: .utility).async {
            let process = Process(), pipe = Pipe()
            process.executableURL = gatewayBinary
            process.arguments = arguments
            process.standardOutput = pipe
            process.standardError = pipe
            do { try process.run() } catch {
                done.resume(returning: (-1, Data(error.localizedDescription.utf8)))
                return
            }
            let output = pipe.fileHandleForReading.readDataToEndOfFile()
            process.waitUntilExit()
            done.resume(returning: (process.terminationStatus, output))
        }
    }
}

@MainActor
final class Monitor: ObservableObject {
    @Published var version: String?
    @Published var stopped = false
    @Published var stats: Stats?
    @Published var publicAddress = ""
    @Published var problem = ""
    @Published var relaunching = false
    @Published var update: Transition?
    private let preview: Bool
    private var misses = 0
    private var answered = false
    private var status: Status?
    private var statusRead = Date.distantPast
    private var nextRelaunch = Date.distantPast
    private let session: URLSession = {
        let settings = URLSessionConfiguration.ephemeral
        settings.timeoutIntervalForRequest = 3
        return URLSession(configuration: settings)
    }()

    init(preview: Stats? = nil, version: String? = nil, update: Transition? = nil) {
        self.preview = preview != nil
        self.update = update
        if let preview {
            stats = preview
            self.version = version
            stopped = version == nil && update == nil
        } else {
            Task { await watch() }
        }
    }

    private func watch() async {
        var tick = 0
        while true {
            await checkHealth()
            if tick % 6 == 0 { await refresh() }
            if tick % 120 == 0 { await readAddress() }
            tick += 1
            try? await Task.sleep(for: .seconds(5))
        }
    }

    private func checkHealth() async {
        let alive = await answers()
        defer { answered = alive }
        let changing = update != nil || FileManager.default.fileExists(atPath: transitionFile.path)
        let wait = changing ? 0 : misses >= doubtfulAfter && alive == answered ? stoppedEvery : alive && misses == 0 && version != nil ? statusEvery : 0
        guard Date().timeIntervalSince(statusRead) >= wait else { return }
        await readStatus(alive: alive)
    }

    private func answers() async -> Bool {
        guard let address = status?.url, let url = URL(string: address + "/healthz"),
              let (_, response) = try? await session.data(from: url) else { return false }
        return (response as? HTTPURLResponse)?.statusCode == 200
    }

    private func readStatus(alive: Bool) async {
        let result = await gateway("status", "--json")
        guard result.status == 0, let read = try? JSONDecoder().decode(Status.self, from: result.output) else {
            problem = "État illisible : " + String(decoding: result.output, as: UTF8.self)
            statusRead = Date()
            misses = alive ? 0 : misses + 1
            if misses >= stoppedAfter {
                version = nil
                stopped = true
                if Date() >= nextRelaunch { await relaunch() }
            }
            return
        }
        status = read
        statusRead = Date()
        update = read.update
        if read.healthy { version = read.version }
        if update != nil || read.healthy && read.running {
            stopped = false
            misses = 0
            return
        }
        misses += 1
        if !read.healthy, misses >= (alive ? doubtfulAfter : 2) {
            version = nil
            stopped = true
        }
        if misses >= (alive ? doubtfulAfter : stoppedAfter), Date() >= nextRelaunch, read.claude { await relaunch() }
    }

    func relaunch() async {
        guard !relaunching, update == nil else { return }
        relaunching = true
        nextRelaunch = Date().addingTimeInterval(60)
        var result = await gateway("restart")
        if result.status == 2 { result = await gateway("install") }
        problem = result.status == 0 ? "" : String(decoding: result.output, as: UTF8.self)
        relaunching = false
        statusRead = .distantPast
    }

    var change: Transition? { update ?? (relaunching ? Transition(kind: "restart", phase: "switch", version: "") : nil) }

    func refresh() async {
        guard !preview else { return }
        let result = await gateway("stats")
        guard result.status == 0 else {
            problem = String(decoding: result.output, as: UTF8.self)
            return
        }
        do {
            stats = try JSONDecoder().decode(Stats.self, from: result.output)
            problem = ""
        } catch { problem = "Chiffres illisibles : \(error.localizedDescription)" }
    }

    private func readAddress() async {
        guard let (data, _) = try? await session.data(from: URL(string: "https://api.anthropic.com/cdn-cgi/trace")!) else { return }
        publicAddress = String(decoding: data, as: UTF8.self).split(separator: "\n")
            .first { $0.hasPrefix("ip=") }.map { String($0.dropFirst(3)) } ?? ""
    }
}

let french = Locale(identifier: "fr_FR")

func compact(_ value: Int) -> String {
    switch value {
    case 1_000_000_000...: (Double(value) / 1e9).formatted(.number.precision(.fractionLength(1)).locale(french)) + " Md"
    case 1_000_000...: (Double(value) / 1e6).formatted(.number.precision(.fractionLength(1)).locale(french)) + " M"
    default: value.formatted(.number.locale(french))
    }
}

func decimal(_ value: Double, _ digits: Int) -> String {
    value.formatted(.number.precision(.fractionLength(digits)).locale(french))
}

struct FailureGroup: Identifiable {
    let id, time, text: String
    var count = 1
}

func grouped(_ failures: [Failure]) -> [FailureGroup] {
    var groups: [FailureGroup] = []
    for failure in failures {
        let text = failure.status > 0 ? "\(failure.status) \(failure.error)" : failure.error
        if groups.last?.text == text {
            groups[groups.count - 1].count += 1
        } else {
            groups.append(FailureGroup(id: failure.id, time: String(failure.at.dropFirst(11).prefix(5)), text: text))
        }
    }
    return groups
}

@MainActor
func menuBarSymbol(_ name: String) -> NSImage {
    let size = NSImage.SymbolConfiguration(pointSize: 18, weight: .semibold)
    let image = NSImage(systemSymbolName: name, accessibilityDescription: "Passerelle Solyzon")?.withSymbolConfiguration(size) ?? NSImage()
    image.isTemplate = true
    return image
}

func moment(_ seconds: Double) -> String {
    Date(timeIntervalSince1970: seconds).formatted(.dateTime.weekday(.abbreviated).hour().minute().locale(french))
}

@main
struct GatewayBar: App {
    @StateObject private var monitor: Monitor
    private let desk = ConsentDesk()

    init() {
        let arguments = CommandLine.arguments
        if arguments.count >= 4, arguments[1] == "--render" {
            Self.render(json: arguments[2], to: arguments[3], dark: arguments.contains("dark"), stopped: arguments.contains("stopped"),
                        phase: ["relay", "switch", "check", "rollback"].first(where: arguments.contains))
            exit(0)
        }
        _monitor = StateObject(wrappedValue: Monitor())
        let desk = desk
        DispatchQueue.main.async { MainActor.assumeIsolated { desk.start() } }
    }

    var body: some Scene {
        MenuBarExtra {
            Panel(monitor: monitor)
        } label: {
            if let change = monitor.change {
                Image(nsImage: menuBarSymbol("arrow.triangle.2.circlepath"))
                Text(change.title)
            } else if monitor.stopped {
                Image(nsImage: menuBarSymbol("exclamationmark.shield.fill"))
                Text("Passerelle arrêtée")
            } else {
                Image(nsImage: menuBarSymbol("lock.shield"))
                if let stats = monitor.stats { Text("\(Int(stats.requestsPerMinute.rounded()))/min \(Int(stats.tokensPerSecond.rounded())) tok/s") }
            }
        }
        .menuBarExtraStyle(.window)
    }
    @MainActor private static func render(json: String, to path: String, dark: Bool, stopped: Bool, phase: String?) {
        NSApplication.shared.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        let back = Color(white: dark ? 0.15 : 0.96)
        let view: NSView
        if let question = try? JSONDecoder().decode(Question.self, from: Data(json.utf8)) {
            view = NSHostingView(rootView: ConsentView(question: question) { _, _ in }.background(back))
        } else if let spot = try? JSONDecoder().decode(Spot.self, from: Data(json.utf8)) {
            view = NSHostingView(rootView: Correction(spot: spot) {}.background(back))
        } else if let sent = readShots(Data(json.utf8)) {
            view = NSHostingView(rootView: ImagesView(gallery: Gallery(preview: sent)).frame(width: 1080, height: 700).background(back))
        } else if let stats = try? JSONDecoder().decode(Stats.self, from: Data(json.utf8)) {
            view = NSHostingView(rootView: Panel(monitor: Monitor(preview: stats, version: stopped ? nil : "0.0.0",
                                                                         update: phase.map { Transition(kind: "update", phase: $0, version: "0.0.1") })).background(back))
        } else { exit(1) }
        let window = NSWindow(contentRect: NSRect(origin: .zero, size: view.fittingSize), styleMask: .borderless, backing: .buffered, defer: false)
        window.contentView = view
        view.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.5))
        guard let bitmap = view.bitmapImageRepForCachingDisplay(in: view.bounds) else { exit(1) }
        view.cacheDisplay(in: view.bounds, to: bitmap)
        guard let image = bitmap.representation(using: .png, properties: [:]) else { exit(1) }
        try? image.write(to: URL(fileURLWithPath: path))
    }
}
