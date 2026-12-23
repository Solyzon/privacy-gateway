import Charts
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

let gatewayURL = "http://127.0.0.1:8787"
let userHome = FileManager.default.homeDirectoryForCurrentUser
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
    private var misses = 0
    private var nextRelaunch = Date.distantPast
    private let session: URLSession = {
        let settings = URLSessionConfiguration.ephemeral
        settings.timeoutIntervalForRequest = 3
        return URLSession(configuration: settings)
    }()

    init() {
        Task { await watch() }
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
        struct Health: Decodable { let version: String }
        if let (data, _) = try? await session.data(from: URL(string: gatewayURL + "/healthz")!),
           let health = try? JSONDecoder().decode(Health.self, from: data) {
            version = health.version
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

let kindNames: [String: (one: String, many: String)] = [
    "SECRET": ("clé ou mot de passe", "clés et mots de passe"), "EMAIL": ("adresse e-mail", "adresses e-mail"),
    "PHONE": ("téléphone", "téléphones"), "ADDRESS": ("adresse postale", "adresses postales"), "IBAN": ("IBAN", "IBAN"),
    "CARD": ("carte bancaire", "cartes bancaires"), "NIR": ("numéro de Sécu", "numéros de Sécu"), "SIREN": ("SIREN", "SIREN"),
    "SIRET": ("SIRET", "SIRET"), "VAT": ("numéro de TVA", "numéros de TVA"), "BIC": ("BIC", "BIC"),
    "BIRTH": ("date de naissance", "dates de naissance"), "ID": ("passeport", "passeports"),
    "image": ("image", "images"), "PDF": ("PDF", "PDF"), "document": ("document", "documents"), "fichier": ("fichier", "fichiers"),
]

struct KindLine: View {
    let item: KindCount
    var color: Color = .primary

    var body: some View {
        let names = kindNames[item.kind] ?? (item.kind, item.kind)
        let name = item.count > 1 ? names.many : names.one
        Line(name: name.prefix(1).uppercased() + name.dropFirst(), value: compact(item.count), color: color)
    }
}

struct Line: View {
    let name: String
    let value: String
    var color: Color = .primary

    var body: some View {
        HStack(alignment: .firstTextBaseline) {
            Text(name).foregroundStyle(.secondary)
            Spacer(minLength: 16)
            Text(value).monospacedDigit().foregroundStyle(color).textSelection(.enabled).multilineTextAlignment(.trailing)
        }
        .accessibilityElement(children: .combine)
    }
}

struct Quota: View {
    let name: String
    let value: Double
    let reset: Double?

    private var color: Color { value >= 0.9 ? .red : value >= 0.7 ? .orange : .green }

    var body: some View {
        HStack {
            Text(name).foregroundStyle(.secondary).frame(width: 56, alignment: .leading)
            Capsule().fill(.quaternary).frame(height: 5).overlay(alignment: .leading) {
                GeometryReader { area in Capsule().fill(color).frame(width: area.size.width * min(max(value, 0), 1)) }
            }
            Text("\(Int((value * 100).rounded())) %").monospacedDigit().frame(width: 42, alignment: .trailing)
            if let reset { Text(moment(reset)).foregroundStyle(.secondary).frame(width: 78, alignment: .trailing).help("Remise à zéro du quota") }
        }
        .accessibilityElement(children: .combine)
    }
}

struct Forecast: View {
    let pace, full: Double?

    var body: some View {
        if let pace, pace >= 0.001 {
            HStack(spacing: 4) {
                if let full {
                    Text("Limite atteinte vers \(moment(full))").foregroundStyle(.orange)
                } else {
                    Text("Tient jusqu'à la remise à zéro")
                }
                Spacer()
                Text("\(decimal(pace * 100, 1)) % par heure").monospacedDigit()
            }
            .font(.caption).foregroundStyle(.secondary)
            .help("Au rythme moyen de la dernière heure, minutes creuses comprises")
            .accessibilityElement(children: .combine)
        }
    }
}

func moment(_ seconds: Double) -> String {
    Date(timeIntervalSince1970: seconds).formatted(.dateTime.weekday(.abbreviated).hour().minute().locale(french))
}

struct AccountView: View {
    let account: Account

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(account.name).lineLimit(1).truncationMode(.middle).textSelection(.enabled)
            if let quota = account.quota5h {
                Quota(name: "5 heures", value: quota, reset: account.reset5h)
                Forecast(pace: account.pace5h, full: account.full5h)
            }
            if let quota = account.quota7d {
                Quota(name: "7 jours", value: quota, reset: account.reset7d)
                Forecast(pace: account.pace7d, full: account.full7d)
            }
            Text(summary).font(.caption).foregroundStyle(.secondary)
        }
    }

    private var summary: String {
        var parts = ["\(compact(account.requests)) requêtes aujourd'hui"]
        if account.activeSessions > 0 { parts.append("\(account.activeSessions) en cours") }
        if let cost = account.costUsd, cost >= 1 { parts.append("environ \(decimal(cost, 0)) $") }
        if account.quota5h == nil, account.quota7d == nil { parts.append("quota pas mesuré depuis sa remise à zéro") }
        return parts.joined(separator: ", ")
    }
}

struct Panel: View {
    @ObservedObject var monitor: Monitor

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text("Passerelle Solyzon").font(.headline)
                Spacer()
                if let version = monitor.version {
                    Text(version).foregroundStyle(.green).monospacedDigit()
                } else {
                    Text(monitor.relaunching ? "Relance en cours" : "Arrêtée").foregroundStyle(.red)
                }
            }
            if let stats = monitor.stats { figures(stats) }
            if !monitor.problem.isEmpty {
                Text(monitor.problem).font(.caption).foregroundStyle(.red).lineLimit(4).textSelection(.enabled)
            }
            Divider()
            HStack {
                Button("Relancer la passerelle") { Task { await monitor.relaunch() } }.disabled(monitor.relaunching)
                Spacer()
                Button("Quitter") { NSApplication.shared.terminate(nil) }
            }
        }
        .font(.callout)
        .padding(14)
        .frame(width: monitor.stats == nil ? 340 : 665)
        .task { await monitor.refresh() }
    }

    private func figures(_ stats: Stats) -> some View {
        HStack(alignment: .top, spacing: 18) {
            VStack(alignment: .leading, spacing: 10) { activity(stats) }.frame(width: 300)
            Divider()
            VStack(alignment: .leading, spacing: 10) { protection(stats) }.frame(width: 300)
        }
        .fixedSize(horizontal: false, vertical: true)
    }

    @ViewBuilder private func activity(_ stats: Stats) -> some View {
        VStack(spacing: 5) {
            Line(name: "Débit", value: "\(decimal(stats.requestsPerMinute, 1)) requêtes/min")
            Line(name: "Écriture", value: "\(Int(stats.tokensPerSecond.rounded())) tok/s")
            Line(name: "Première réponse", value: "\(decimal(Double(stats.firstByteMs) / 1000, 1)) s")
            Line(name: "Ping Anthropic", value: "\(stats.connectMs) ms")
            Line(name: "Sessions en cours", value: "\(stats.activeSessions)")
        }
        Divider()
        Text("Aujourd'hui").font(.subheadline.bold())
        Chart(stats.hours) { hour in
            BarMark(x: .value("Heure", hour.hour), y: .value("Requêtes", hour.requests - hour.errors), width: 8).foregroundStyle(.blue)
            BarMark(x: .value("Heure", hour.hour), y: .value("Erreurs", hour.errors), width: 8).foregroundStyle(.red)
        }
        .chartXScale(domain: -0.5 ... 23.5)
        .chartXAxis { AxisMarks(values: [0, 6, 12, 18, 23]) { value in AxisValueLabel { Text("\(value.as(Int.self) ?? 0) h") } } }
        .frame(height: 76)
        .accessibilityLabel("Requêtes par heure, erreurs en rouge")
        VStack(spacing: 5) {
            Line(name: "Requêtes", value: compact(stats.requests))
            Line(name: "Erreurs", value: "\(stats.errors)", color: stats.errors > 0 ? .orange : .primary)
            Line(name: "Sessions", value: "\(stats.sessions)")
            Line(name: "Tokens lus", value: compact(stats.inputTokens))
            Line(name: "Tokens écrits", value: compact(stats.outputTokens))
            if let cost = stats.costUsd { Line(name: "Équivalent API", value: "environ \(decimal(cost, 0)) $") }
            if let cost = stats.costAtMidnightUsd { Line(name: "À minuit, à ce rythme", value: "environ \(decimal(cost, 0)) $") }
        }
        if !stats.lastErrors.isEmpty {
            Divider()
            Text("Dernières erreurs").font(.subheadline.bold())
            ForEach(grouped(stats.lastErrors)) { group in
                HStack(alignment: .firstTextBaseline) {
                    Text(group.time).foregroundStyle(.secondary).monospacedDigit().frame(width: 40, alignment: .leading)
                    Text(group.text).lineLimit(3).textSelection(.enabled)
                    Spacer(minLength: 8)
                    if group.count > 1 { Text("\(group.count) fois").foregroundStyle(.secondary).fixedSize() }
                }
                .accessibilityElement(children: .combine)
            }
        }
    }

    @ViewBuilder private func protection(_ stats: Stats) -> some View {
        HStack(alignment: .firstTextBaseline) {
            Text("Masqué aujourd'hui").font(.subheadline.bold())
            Spacer()
            if stats.maskMs > 0 { Text("\(decimal(stats.maskMs, 0)) ms par requête").font(.caption).foregroundStyle(.secondary) }
        }
        VStack(spacing: 5) {
            if stats.masked.isEmpty { Text("Rien à masquer pour l'instant").foregroundStyle(.secondary).frame(maxWidth: .infinity, alignment: .leading) }
            ForEach(stats.masked, id: \.kind) { KindLine(item: $0, color: .green) }
        }
        if !stats.visible.isEmpty {
            Text("Parti en clair").font(.subheadline.bold())
            VStack(spacing: 5) { ForEach(stats.visible, id: \.kind) { KindLine(item: $0, color: .orange) } }
        }
        if !stats.accounts.isEmpty {
            Divider()
            Text(stats.accounts.count > 1 ? "Comptes" : "Compte").font(.subheadline.bold())
            ForEach(stats.accounts) { AccountView(account: $0) }
        }
        Divider()
        VStack(spacing: 5) {
            if !monitor.publicAddress.isEmpty { Line(name: "Mon adresse", value: monitor.publicAddress) }
            ForEach(stats.endpoints) { endpoint in
                Line(name: endpoint.address, value: "\(compact(endpoint.requests)) req")
            }
        }
        .font(.caption)
    }
}

@main
struct GatewayBar: App {
    @StateObject private var monitor = Monitor()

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
}
