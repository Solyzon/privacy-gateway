import SwiftUI

enum Theme {
    static let width = 360.0, gutter = 14.0, radius = 12.0, slip = 62.0
    static let brand = Color(red: 0.255, green: 0.702, blue: 0.902)
    static let veil = 0.74, card = 0.08
    static let quiet = Color.primary.opacity(0.8)
    static let warningAt = 0.7, alarmAt = 0.9

    static func level(_ value: Double) -> Color { value >= alarmAt ? .red : value >= warningAt ? .orange : .green }
}

/** Trafic du jour, une barre par heure.
    Panel (GatewayPanel.swift) */
struct Traffic: View {
    let hours: [Hour]

    var body: some View {
        Canvas { context, size in
            let floor = size.height - 16, slot = size.width / 24
            let peak = Double(max(1, hours.map(\.requests).max() ?? 1))
            let now = Calendar.current.component(.hour, from: Date())
            for hour in 0..<24 {
                let left = slot * Double(hour) + 1.5, width = slot - 3
                func bar(_ from: Double, _ count: Int, _ color: Color) -> Double {
                    guard count > 0 else { return from }
                    let height = max(3, (floor - 4) * Double(count) / peak)
                    context.fill(Path(roundedRect: CGRect(x: left, y: from - height, width: width, height: height), cornerRadius: 2.5), with: .color(color))
                    return from - height - 1
                }
                guard let figures = hours.first(where: { $0.hour == hour }), figures.requests > 0 else {
                    context.fill(Path(roundedRect: CGRect(x: left, y: floor - 3, width: width, height: 3), cornerRadius: 1.5), with: .color(.primary.opacity(hour <= now ? 0.14 : 0.07)))
                    continue
                }
                let top = bar(floor, figures.requests - figures.errors, hour == now ? Theme.brand : Theme.brand.opacity(0.45))
                _ = bar(top, figures.errors, .red)
            }
            for hour in [0, 6, 12, 18] {
                context.draw(Text("\(hour) h").font(.subheadline).foregroundStyle(Theme.quiet), at: CGPoint(x: slot * Double(hour) + 1.5, y: size.height - 5), anchor: .leading)
            }
        }
        .frame(height: 72)
        .accessibilityLabel("Requêtes par heure, erreurs en rouge")
    }
}

/** Quota en anneau, vert puis orange puis rouge.
    QuotaRow (GatewayPanel.swift) */
struct Ring: View {
    let value: Double

    var body: some View {
        ZStack {
            Circle().stroke(.primary.opacity(0.1), lineWidth: 5)
            Circle().trim(from: 0, to: min(max(value, 0.01), 1)).rotation(.degrees(-90))
                .stroke(Theme.level(value), style: StrokeStyle(lineWidth: 5, lineCap: .round))
            Text("\(Int((value * 100).rounded())) %").font(.subheadline.weight(.semibold)).monospacedDigit()
        }
        .padding(2.5)
        .frame(width: 52, height: 52)
        .accessibilityHidden(true)
    }
}
