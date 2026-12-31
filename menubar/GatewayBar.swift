import CryptoKit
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

let userHome = FileManager.default.homeDirectoryForCurrentUser

func stateFile(_ name: String) -> String? {
    let file = userHome.appendingPathComponent(".solyzon/privacy-gateway/" + name)
    return (try? String(contentsOf: file, encoding: .utf8))?.trimmingCharacters(in: .whitespacesAndNewlines)
}

var gatewayPort: String { stateFile("port") ?? "8787" }
var gatewayBase: String { "http://127.0.0.1:" + gatewayPort }
var gatewayURL: String { stateFile("secret").map { gatewayBase + "/" + $0 } ?? gatewayBase }

func provenVersion(_ session: URLSession) async -> String? {
    struct Health: Decodable { let proof: String?, version: String? }
    func ask(_ address: String) async -> Health? {
        guard let url = URL(string: address), let (data, _) = try? await session.data(from: url) else { return nil }
        return try? JSONDecoder().decode(Health.self, from: data)
    }
    guard let secret = stateFile("secret") else { return await ask(gatewayBase + "/healthz")?.version }
    let challenge = UUID().uuidString
    let message = Data("healthz\n\(gatewayPort)\n\(challenge)".utf8)
    let expected = HMAC<SHA256>.authenticationCode(for: message, using: SymmetricKey(data: Data(secret.utf8)))
        .map { String(format: "%02x", $0) }.joined()
    guard await ask(gatewayBase + "/healthz?challenge=" + challenge)?.proof == expected else { return nil }
    return await ask(gatewayURL + "/healthz")?.version
}
let gatewayBinary = userHome.appendingPathComponent(".solyzon/privacy-gateway/bin/privacy-gateway")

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
    @Published var stats: Stats?
    @Published var publicAddress = ""
    @Published var problem = ""
    @Published var relaunching = false
    private let preview: Bool
    private var misses = 0
    private var nextRelaunch = Date.distantPast
    private let session: URLSession = {
        let settings = URLSessionConfiguration.ephemeral
        settings.timeoutIntervalForRequest = 3
        return URLSession(configuration: settings)
    }()

    init(preview: Stats? = nil, version: String? = nil) {
        self.preview = preview != nil
        if let preview {
            stats = preview
            self.version = version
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
        if let running = await provenVersion(session) {
            version = running
            misses = 0
            return
        }
        misses += 1
        guard misses >= 2 else { return }
        version = nil
        if misses >= 3, Date() >= nextRelaunch, isWired { await relaunch() }
    }

    private var isWired: Bool {
        guard let data = try? Data(contentsOf: userHome.appendingPathComponent(".claude/settings.json")),
              let settings = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let environment = settings["env"] as? [String: Any] else { return false }
        return environment["ANTHROPIC_BASE_URL"] as? String == gatewayURL
    }

    func relaunch() async {
        guard !relaunching else { return }
        relaunching = true
        nextRelaunch = Date().addingTimeInterval(60)
        let result = await gateway("install")
        problem = result.status == 0 ? "" : String(decoding: result.output, as: UTF8.self)
        relaunching = false
    }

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

    init() {
        let arguments = CommandLine.arguments
        if arguments.count >= 4, arguments[1] == "--render" {
            Self.render(json: arguments[2], to: arguments[3], dark: arguments.contains("dark"), stopped: arguments.contains("stopped"))
            exit(0)
        }
        _monitor = StateObject(wrappedValue: Monitor())
    }

    var body: some Scene {
        MenuBarExtra {
            Panel(monitor: monitor)
        } label: {
            if monitor.version == nil {
                Image(nsImage: menuBarSymbol("exclamationmark.shield.fill"))
                Text("Passerelle arrêtée")
            } else {
                Image(nsImage: menuBarSymbol("lock.shield"))
                if let stats = monitor.stats { Text("\(Int(stats.requestsPerMinute.rounded()))/min \(Int(stats.tokensPerSecond.rounded())) tok/s") }
            }
        }
        .menuBarExtraStyle(.window)
    }
    @MainActor private static func render(json: String, to path: String, dark: Bool, stopped: Bool) {
        NSApplication.shared.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        guard let stats = try? JSONDecoder().decode(Stats.self, from: Data(json.utf8)) else { exit(1) }
        let panel = Panel(monitor: Monitor(preview: stats, version: stopped ? nil : "0.0.0"))
        let view = NSHostingView(rootView: panel.background(Color(white: dark ? 0.15 : 0.96)))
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
