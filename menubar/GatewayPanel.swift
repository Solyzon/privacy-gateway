import SwiftUI

struct Kind {
    let short, one, many, symbol: String
}

let kinds: [String: Kind] = [
    "SECRET": Kind(short: "Secrets", one: "clé ou mot de passe", many: "clés et mots de passe", symbol: "key.fill"),
    "EMAIL": Kind(short: "E-mails", one: "adresse e-mail", many: "adresses e-mail", symbol: "at"),
    "PHONE": Kind(short: "Téléphones", one: "téléphone", many: "téléphones", symbol: "phone.fill"),
    "ADDRESS": Kind(short: "Adresses", one: "adresse postale", many: "adresses postales", symbol: "house.fill"),
    "NAME": Kind(short: "Noms", one: "nom", many: "noms", symbol: "person.fill"),
    "PRIVATE": Kind(short: "Privées", one: "valeur à toujours masquer", many: "valeurs à toujours masquer", symbol: "hand.raised.fill"),
    "IBAN": Kind(short: "IBAN", one: "IBAN", many: "IBAN", symbol: "building.columns.fill"),
    "CARD": Kind(short: "Cartes", one: "carte bancaire", many: "cartes bancaires", symbol: "creditcard.fill"),
    "NIR": Kind(short: "N° de Sécu", one: "numéro de Sécu", many: "numéros de Sécu", symbol: "cross.case.fill"),
    "SIREN": Kind(short: "SIREN", one: "SIREN", many: "SIREN", symbol: "building.2.fill"),
    "SIRET": Kind(short: "SIRET", one: "SIRET", many: "SIRET", symbol: "building.2.fill"),
    "VAT": Kind(short: "N° de TVA", one: "numéro de TVA", many: "numéros de TVA", symbol: "percent"),
    "BIC": Kind(short: "BIC", one: "BIC", many: "BIC", symbol: "building.columns.fill"),
    "BIRTH": Kind(short: "Naissances", one: "date de naissance", many: "dates de naissance", symbol: "calendar"),
    "ID": Kind(short: "Identité", one: "numéro de pièce d'identité", many: "numéros de pièce d'identité", symbol: "person.text.rectangle.fill"),
    "image": Kind(short: "Images", one: "image", many: "images", symbol: "photo"),
    "PDF": Kind(short: "PDF", one: "PDF", many: "PDF", symbol: "doc.richtext"),
    "document": Kind(short: "Documents", one: "document", many: "documents", symbol: "doc.text"),
    "fichier": Kind(short: "Fichiers", one: "fichier", many: "fichiers", symbol: "doc"),
]

struct Card: ViewModifier {
    func body(content: Content) -> some View {
        content.padding(Theme.inside).frame(maxWidth: .infinity, alignment: .leading)
            .background(.primary.opacity(Theme.card), in: RoundedRectangle(cornerRadius: Theme.radius, style: .continuous))
    }
}

struct KindRow: View {
    let item: KindCount

    var body: some View {
        let kind = kinds[item.kind] ?? Kind(short: item.kind, one: item.kind, many: item.kind, symbol: "eye.slash")
        HStack(spacing: 7) {
            Image(systemName: kind.symbol).font(.system(size: 11, weight: .medium)).foregroundStyle(Theme.brand).frame(width: 16).accessibilityHidden(true)
            Text(kind.short).foregroundStyle(Theme.quiet)
            Spacer(minLength: 4)
            Text(compact(item.count)).fontWeight(.semibold).monospacedDigit()
        }
        .lineLimit(1)
        .accessibilityElement(children: .combine)
    }
}

struct Figure: View {
    let name, value: String
    var color = Color.primary

    var body: some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(value).font(.body.weight(.semibold)).monospacedDigit().foregroundStyle(color).textSelection(.enabled)
            Text(name).font(.subheadline).foregroundStyle(Theme.quiet)
        }
        .lineLimit(1).minimumScaleFactor(0.8)
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
    }
}

struct QuotaRow: View {
    let name: String
    let value: Double
    let reset, pace, full: Double?

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 8) {
                Text(name).frame(width: 52, alignment: .leading)
                Gauge(value: value)
                Text("\(Int((value * 100).rounded())) %").fontWeight(.semibold).monospacedDigit().frame(width: 42, alignment: .trailing)
            }
            HStack(spacing: 4) {
                if let pace, pace >= 0.001, let full {
                    Text("Limite \(moment(full))").fontWeight(.medium).foregroundStyle(.orange)
                    if let reset { Text("remise à zéro \(moment(reset))").foregroundStyle(Theme.quiet) }
                } else if let reset {
                    Text("Remise à zéro \(moment(reset))").foregroundStyle(Theme.quiet)
                }
                Spacer(minLength: 4)
                if let pace, pace >= 0.001 {
                    Text("+\(decimal(pace * 100, 1)) %/h").monospacedDigit().foregroundStyle(Theme.quiet)
                        .help("Au rythme moyen de la dernière heure, minutes creuses comprises")
                }
            }
            .font(.subheadline)
        }
        .lineLimit(1).minimumScaleFactor(0.85)
        .accessibilityElement(children: .combine)
    }
}

struct AccountCard: View {
    let account: Account

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(account.name).fontWeight(.semibold).lineLimit(1).truncationMode(.middle).textSelection(.enabled)
            if !account.idle { Text(account.activity).font(.subheadline).foregroundStyle(Theme.quiet).lineLimit(1).monospacedDigit().padding(.top, -6) }
            if let quota = account.quota5h { QuotaRow(name: "5 heures", value: quota, reset: account.reset5h, pace: account.pace5h, full: account.full5h) }
            if let quota = account.quota7d { QuotaRow(name: "7 jours", value: quota, reset: account.reset7d, pace: account.pace7d, full: account.full7d) }
            if !account.measured { Text("Quota pas encore mesuré").font(.subheadline).foregroundStyle(Theme.quiet) }
        }
        .modifier(Card())
    }
}

extension Account {
    var measured: Bool { quota5h != nil || quota7d != nil }
    var idle: Bool { requests == 0 && !measured }

    var activity: String {
        var parts = ["\(compact(requests)) requêtes"]
        if activeSessions > 0 { parts.append("\(activeSessions) \(activeSessions > 1 ? "sessions" : "session") en cours") }
        if let costUsd, costUsd >= 1 { parts.append("≈ \(decimal(costUsd, 0)) $") }
        return parts.joined(separator: ", ")
    }
}

struct Action: View {
    let title, symbol: String
    var size = 28.0
    let run: () -> Void
    @State private var hovered = false

    var body: some View {
        Button(action: run) {
            Image(systemName: symbol).font(.system(size: size < 28 ? 10 : 13, weight: .medium))
                .frame(width: size, height: size)
                .background(.primary.opacity(hovered ? 0.09 : 0), in: RoundedRectangle(cornerRadius: 7, style: .continuous))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
        .help(title).accessibilityLabel(title)
    }
}

struct Panel: View {
    @ObservedObject var monitor: Monitor
    @AppStorage("details") private var details = false
    @AppStorage("dismissed") private var dismissed = ""
    @State private var height = 440.0

    var body: some View {
        ScrollView {
            content.onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
        }
        .scrollBounceBehavior(.basedOnSize)
        .background(Color(nsColor: .windowBackgroundColor).opacity(Theme.veil).ignoresSafeArea())
        .frame(width: Theme.width, height: min(height, (NSScreen.main?.visibleFrame.height ?? 900) - Theme.gutter))
        .task { await monitor.refresh() }
    }

    private var content: some View {
        VStack(alignment: .leading, spacing: 8) {
            hero
            if monitor.stopped && monitor.change == nil {
                Button { Task { await monitor.relaunch() } } label: { Text("Relancer").fontWeight(.semibold).frame(maxWidth: .infinity) }
                    .buttonStyle(.borderedProminent).controlSize(.large).tint(Theme.brand)
            }
            if !monitor.problem.isEmpty { notice(Text(monitor.problem).font(.subheadline), .red) }
            if let stats = monitor.stats {
                let recent = stats.lastErrors.filter { $0.at > dismissed && $0.recent }
                if !recent.isEmpty { failures(recent) }
                if !stats.masked.isEmpty || !stats.visible.isEmpty { protection(stats) }
                ForEach(stats.accounts.filter { !$0.idle }) { AccountCard(account: $0) }
                traffic(stats)
                more(stats)
            }
        }
        .padding(Theme.gutter)
    }

    private var hero: some View {
        let running = !monitor.stopped, change = monitor.change
        let count = monitor.stats?.masked.filter { $0.kind != "image" && $0.kind != "PDF" }.reduce(0) { $0 + $1.count } ?? 0
        return HStack(alignment: .top, spacing: 0) {
            VStack(alignment: .leading, spacing: 2) {
                Text(change.map { "\($0.title) en cours" } ?? (running ? (count == 0 ? "Rien à masquer" : "\(compact(count)) \(count > 1 ? "infos masquées" : "info masquée")") : "Passerelle arrêtée"))
                    .font(.title3.bold()).monospacedDigit()
                HStack(spacing: 5) {
                    Circle().fill(change != nil ? .orange : running ? .green : .red).frame(width: 7, height: 7)
                    Text(change?.detail ?? (running ? "Active, \(decimal(monitor.stats?.maskMs ?? 0, 0)) ms par requête" : "Aucune réponse"))
                        .font(.subheadline).foregroundStyle(Theme.quiet).monospacedDigit()
                }
            }
            .lineLimit(1).minimumScaleFactor(0.8)
            Spacer(minLength: 8)
            Action(title: "Images masquées", symbol: "photo.on.rectangle") { ImagesDesk.shared.open() }
            Action(title: monitor.change.map { "\($0.title)…" } ?? "Relancer la passerelle", symbol: "arrow.clockwise") { Task { await monitor.relaunch() } }
                .disabled(monitor.change != nil)
            Action(title: "Quitter", symbol: "power") { NSApplication.shared.terminate(nil) }
        }
        .padding(.leading, 2)
    }

    private func protection(_ stats: Stats) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            if !stats.masked.isEmpty {
                LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: 20), count: 2), spacing: 6) {
                    ForEach(stats.masked, id: \.kind) { KindRow(item: $0) }
                }
            }
            if !stats.visible.isEmpty {
                if !stats.masked.isEmpty { Divider() }
                Label(stats.visible.map { "\(compact($0.count)) \($0.count > 1 ? kinds[$0.kind]?.many ?? $0.kind : kinds[$0.kind]?.one ?? $0.kind)" }.joined(separator: ", ") + " en clair", systemImage: "eye")
                    .font(.subheadline.weight(.medium)).foregroundStyle(.orange)
            }
        }
        .modifier(Card())
    }

    private func traffic(_ stats: Stats) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 4) {
                Text(decimal(stats.requestsPerMinute, 0)).fontWeight(.semibold)
                Text("requêtes/min").foregroundStyle(Theme.quiet)
                Spacer(minLength: 8)
                Text("\(Int(stats.tokensPerSecond.rounded()))").fontWeight(.semibold)
                Text("tokens/s").foregroundStyle(Theme.quiet)
            }
            .monospacedDigit()
            Traffic(hours: stats.hours)
        }
        .modifier(Card())
    }

    @ViewBuilder private func more(_ stats: Stats) -> some View {
        Button { details.toggle() } label: {
            HStack(spacing: 6) {
                Image(systemName: "chevron.right").font(.system(size: 10, weight: .semibold)).rotationEffect(.degrees(details ? 90 : 0)).frame(width: 12)
                Text("Détails").fontWeight(.medium)
                Spacer()
            }
            .padding(.horizontal, Theme.inside).frame(height: 28).contentShape(Rectangle())
        }
        .buttonStyle(.plain).accessibilityValue(details ? "Ouvert" : "Fermé")
        if details {
            today(stats)
            footer(stats)
        }
    }

    private func today(_ stats: Stats) -> some View {
        Grid(alignment: .leading, horizontalSpacing: 8, verticalSpacing: 8) {
            GridRow {
                Figure(name: "requêtes", value: compact(stats.requests))
                Figure(name: "sessions, \(stats.activeSessions) \(stats.activeSessions > 1 ? "actives" : "active")", value: "\(stats.sessions)")
                Figure(name: "première réponse", value: "\(decimal(Double(stats.firstByteMs) / 1000, 1)) s")
            }
            GridRow {
                Figure(name: "tokens lus", value: compact(stats.inputTokens))
                Figure(name: "tokens écrits", value: compact(stats.outputTokens))
                Figure(name: "ping Anthropic", value: "\(stats.connectMs) ms")
            }
            GridRow {
                Figure(name: "équivalent API", value: stats.costUsd.map { "≈ \(decimal($0, 0)) $" } ?? "?")
                Figure(name: "à minuit", value: stats.costAtMidnightUsd.map { "≈ \(decimal($0, 0)) $" } ?? "?").help("Équivalent API à minuit, à ce rythme")
                Figure(name: stats.errors > 1 ? "erreurs" : "erreur", value: "\(stats.errors)")
                    .help(grouped(stats.lastErrors).map { "\($0.time) \($0.text)" }.joined(separator: "\n"))
            }
        }
        .modifier(Card())
    }

    private func failures(_ recent: [Failure]) -> some View {
        notice(HStack(alignment: .top, spacing: 4) {
            VStack(alignment: .leading, spacing: 5) {
                ForEach(grouped(recent)) { group in
                    HStack(alignment: .firstTextBaseline, spacing: 6) {
                        Text(group.time).foregroundStyle(Theme.quiet).monospacedDigit()
                        Text(group.text).lineLimit(2).textSelection(.enabled)
                        Spacer(minLength: 4)
                        if group.count > 1 { Text("\(group.count) fois").foregroundStyle(Theme.quiet).fixedSize() }
                    }
                    .accessibilityElement(children: .combine)
                }
            }
            Action(title: "Fermer", symbol: "xmark", size: 20) { dismissed = recent.map(\.at).max() ?? dismissed }
        }
        .font(.subheadline), .orange)
    }

    private func notice(_ content: some View, _ color: Color) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(color)
            content.fixedSize(horizontal: false, vertical: true).frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(10)
        .background(color.opacity(0.13), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
    }

    private func footer(_ stats: Stats) -> some View {
        VStack(spacing: 3) {
            ForEach(stats.accounts.filter(\.idle)) { line($0.name, "pas utilisé aujourd'hui") }
            if !monitor.publicAddress.isEmpty { line("Mon adresse", monitor.publicAddress) }
            ForEach(stats.endpoints) { line($0.address, "\(compact($0.requests)) requêtes") }
            line("Passerelle Solyzon", monitor.version ?? "arrêtée")
        }
        .font(.subheadline).foregroundStyle(Theme.quiet)
        .padding(.horizontal, Theme.inside)
    }

    private func line(_ name: String, _ value: String) -> some View {
        HStack {
            Text(name).lineLimit(1).truncationMode(.middle)
            Spacer(minLength: 12)
            Text(value).monospacedDigit().fixedSize()
        }
        .textSelection(.enabled)
        .accessibilityElement(children: .combine)
    }
}
