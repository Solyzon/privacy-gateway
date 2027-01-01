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
        content.padding(12).frame(maxWidth: .infinity, alignment: .leading)
            .background(.primary.opacity(Theme.card), in: RoundedRectangle(cornerRadius: Theme.radius, style: .continuous))
    }
}

struct Slip: View {
    let item: KindCount
    let hidden: Bool

    var body: some View {
        let kind = kinds[item.kind] ?? Kind(short: item.kind, one: item.kind, many: item.kind, symbol: "eye.slash")
        VStack(spacing: 3) {
            Image(systemName: kind.symbol).font(.system(size: 15, weight: .medium)).foregroundStyle(.white)
                .frame(width: 36, height: 36).background((hidden ? Theme.brand : .orange).gradient, in: Circle())
                .padding(.bottom, 2).accessibilityHidden(true)
            Text(compact(item.count)).font(.body.weight(.semibold)).monospacedDigit().foregroundStyle(hidden ? Color.primary : .orange)
            Text(kind.short).font(.subheadline).foregroundStyle(Theme.quiet).lineLimit(1).minimumScaleFactor(0.85).frame(height: 15)
        }
        .frame(width: Theme.slip)
        .help("\(compact(item.count)) \(item.count > 1 ? kind.many : kind.one) \(hidden ? "masqués avant l'envoi" : "envoyés tels quels")")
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
        HStack(spacing: 12) {
            Ring(value: value)
            VStack(alignment: .leading, spacing: 1) {
                HStack(alignment: .firstTextBaseline) {
                    Text(name).font(.body.weight(.medium))
                    Spacer(minLength: 4)
                    if let pace, pace >= 0.001 {
                        Text("+\(decimal(pace * 100, 1)) %/h").font(.subheadline).monospacedDigit().foregroundStyle(Theme.quiet)
                            .help("Au rythme moyen de la dernière heure, minutes creuses comprises")
                    }
                }
                if let pace, pace >= 0.001 {
                    if let full {
                        Text("Limite atteinte vers \(moment(full))").font(.subheadline.weight(.medium)).foregroundStyle(.orange)
                    } else {
                        Text("Tient jusqu'à la remise à zéro").font(.subheadline).foregroundStyle(Theme.quiet)
                    }
                }
                if let reset { Text("Remise à zéro \(moment(reset))").font(.subheadline).foregroundStyle(Theme.quiet) }
            }
            .lineLimit(1).minimumScaleFactor(0.85)
        }
        .accessibilityElement(children: .combine)
    }
}

struct AccountCard: View {
    let account: Account

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            VStack(alignment: .leading, spacing: 1) {
                Text(account.name).font(.body.weight(.semibold)).lineLimit(1).truncationMode(.middle).textSelection(.enabled)
                Text(summary).font(.subheadline).foregroundStyle(Theme.quiet).monospacedDigit()
            }
            if let quota = account.quota5h { QuotaRow(name: "5 heures", value: quota, reset: account.reset5h, pace: account.pace5h, full: account.full5h) }
            if let quota = account.quota7d { QuotaRow(name: "7 jours", value: quota, reset: account.reset7d, pace: account.pace7d, full: account.full7d) }
        }
        .modifier(Card())
    }

    private var summary: String {
        var parts = ["\(compact(account.requests)) requêtes"]
        if account.activeSessions > 0 { parts.append("\(account.activeSessions) \(account.activeSessions > 1 ? "sessions" : "session") en cours") }
        if let cost = account.costUsd, cost >= 1 { parts.append("environ \(decimal(cost, 0)) $") }
        if !account.measured { parts.append("quota pas encore mesuré") }
        return parts.joined(separator: ", ")
    }
}

extension Account {
    var measured: Bool { quota5h != nil || quota7d != nil }
    var idle: Bool { requests == 0 && !measured }
}

struct Action: View {
    let title, symbol: String
    let run: () -> Void
    @State private var hovered = false

    var body: some View {
        Button(action: run) {
            VStack(spacing: 4) {
                Image(systemName: symbol).font(.system(size: 15, weight: .medium)).frame(height: 18)
                Text(title).font(.subheadline)
            }
            .frame(maxWidth: .infinity).padding(.vertical, 7)
            .background(.primary.opacity(hovered ? 0.09 : 0), in: RoundedRectangle(cornerRadius: 8, style: .continuous))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
    }
}

struct Panel: View {
    @ObservedObject var monitor: Monitor
    @State private var height = 700.0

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
        VStack(alignment: .leading, spacing: 0) {
            VStack(alignment: .leading, spacing: 12) {
                hero
                if !monitor.problem.isEmpty { notice(Text(monitor.problem).font(.subheadline), .red) }
                if let stats = monitor.stats { figures(stats) }
            }
            .padding(.horizontal, Theme.gutter).padding(.vertical, 12)
            Divider()
            HStack(spacing: 2) {
                Action(title: monitor.change.map { "\($0.title)…" } ?? "Relancer", symbol: "arrow.clockwise") { Task { await monitor.relaunch() } }
                    .disabled(monitor.change != nil).help("Relancer la passerelle")
                Action(title: "Images", symbol: "photo.on.rectangle") { ImagesDesk.shared.open() }.help("Images avant et après masquage")
                Action(title: "Quitter", symbol: "xmark") { NSApplication.shared.terminate(nil) }
            }
            .padding(6)
        }
    }

    private func traffic(_ stats: Stats) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .top) {
                speed(decimal(stats.requestsPerMinute, 1), "requêtes par minute")
                Spacer()
                speed("\(Int(stats.tokensPerSecond.rounded()))", "tokens par seconde")
                Spacer()
            }
            Traffic(hours: stats.hours)
        }
        .modifier(Card())
    }

    private func speed(_ value: String, _ unit: String) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(value).font(.title3.weight(.semibold)).monospacedDigit()
            Text(unit).font(.subheadline).foregroundStyle(Theme.quiet)
        }
        .accessibilityElement(children: .combine)
    }

    private var hero: some View {
        let running = !monitor.stopped, change = monitor.change
        let count = monitor.stats?.masked.filter { $0.kind != "image" && $0.kind != "PDF" }.reduce(0) { $0 + $1.count } ?? 0
        return HStack {
            VStack(alignment: .leading, spacing: 1) {
                Text("Passerelle Solyzon \(monitor.version ?? "")").font(.subheadline).foregroundStyle(Theme.quiet)
                Text(change.map { "\($0.title) en cours" } ?? (running ? (count == 0 ? "Rien à masquer" : "\(compact(count)) \(count > 1 ? "infos masquées" : "info masquée")") : "Passerelle arrêtée"))
                    .font(.title2.bold()).monospacedDigit()
                Text(change?.detail ?? (running ? "aujourd'hui, \(decimal(monitor.stats?.maskMs ?? 0, 0)) ms par requête" : "Clique sur Relancer"))
                    .font(.body).foregroundStyle(Theme.quiet).monospacedDigit()
            }
            .lineLimit(1).minimumScaleFactor(0.8).fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
            HStack(spacing: 5) {
                Circle().fill(change != nil ? .orange : running ? .green : .red).frame(width: 7, height: 7)
                Text(change?.title ?? (running ? "Active" : "Arrêtée")).font(.subheadline.weight(.medium))
            }
        }
    }

    @ViewBuilder private func figures(_ stats: Stats) -> some View {
        if !stats.masked.isEmpty || !stats.visible.isEmpty { slips(stats) }
        ForEach(stats.accounts.filter { !$0.idle }) { AccountCard(account: $0) }
        traffic(stats)
        today(stats)
        if !stats.lastErrors.isEmpty { failures(stats) }
        footer(stats)
    }

    private func slips(_ stats: Stats) -> some View {
        HStack(alignment: .top, spacing: 10) {
            if !stats.masked.isEmpty {
                VStack(alignment: .leading, spacing: 10) {
                    Text("Masqué").font(.subheadline.weight(.semibold))
                    LazyVGrid(columns: [GridItem(.adaptive(minimum: Theme.slip, maximum: Theme.slip), spacing: 2, alignment: .leading)], alignment: .leading, spacing: 10) {
                        ForEach(stats.masked, id: \.kind) { Slip(item: $0, hidden: true) }
                    }
                }
            }
            if !stats.visible.isEmpty {
                if !stats.masked.isEmpty { Divider() }
                let columns = min(stats.visible.count, stats.masked.count > 2 ? 1 : 2)
                VStack(alignment: .leading, spacing: 10) {
                    Text("En clair").font(.subheadline.weight(.semibold)).foregroundStyle(.orange)
                    LazyVGrid(columns: Array(repeating: GridItem(.fixed(Theme.slip), spacing: 2), count: columns), spacing: 10) {
                        ForEach(stats.visible, id: \.kind) { Slip(item: $0, hidden: false) }
                    }
                }
                .frame(width: (Theme.slip + 2) * Double(columns))
            }
        }
        .fixedSize(horizontal: false, vertical: true)
        .modifier(Card())
    }

    private func today(_ stats: Stats) -> some View {
        Grid(alignment: .leading, horizontalSpacing: 8, verticalSpacing: 10) {
            GridRow {
                Figure(name: "requêtes", value: compact(stats.requests))
                Figure(name: "sessions, \(stats.activeSessions) \(stats.activeSessions > 1 ? "actives" : "active")", value: "\(stats.sessions)")
                Figure(name: stats.errors > 1 ? "erreurs" : "erreur", value: "\(stats.errors)", color: stats.errors > 0 ? .orange : .primary)
            }
            GridRow {
                Figure(name: "tokens lus", value: compact(stats.inputTokens))
                Figure(name: "tokens écrits", value: compact(stats.outputTokens))
                Figure(name: "première réponse", value: "\(decimal(Double(stats.firstByteMs) / 1000, 1)) s")
            }
            GridRow {
                Figure(name: "équivalent API", value: stats.costUsd.map { "≈ \(decimal($0, 0)) $" } ?? "?")
                Figure(name: "à minuit", value: stats.costAtMidnightUsd.map { "≈ \(decimal($0, 0)) $" } ?? "?").help("Équivalent API à minuit, à ce rythme")
                Figure(name: "ping Anthropic", value: "\(stats.connectMs) ms")
            }
        }
        .modifier(Card())
    }

    private func failures(_ stats: Stats) -> some View {
        notice(VStack(alignment: .leading, spacing: 5) {
            ForEach(grouped(stats.lastErrors)) { group in
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Text(group.time).foregroundStyle(Theme.quiet).monospacedDigit()
                    Text(group.text).lineLimit(2).textSelection(.enabled)
                    Spacer(minLength: 4)
                    if group.count > 1 { Text("\(group.count) fois").foregroundStyle(Theme.quiet).fixedSize() }
                }
                .accessibilityElement(children: .combine)
            }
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
        }
        .font(.subheadline).foregroundStyle(Theme.quiet)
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
