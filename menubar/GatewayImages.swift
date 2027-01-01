import PDFKit
import SwiftUI

private struct SentImage: Decodable {
    let at: Double
    let kind: String
    let hidden: [String: Int]?
    let sent: Data
    let before: Data?
    let spots: [Spot]?
}

/** Un passage d'une image, placé de 0 à 1 : caché quand il a un type, sinon lisible.
    Correction (GatewayImages.swift) */
struct Spot: Decodable, Equatable {
    let page: Int
    let x, y, w, h: Double
    let kind, value: String?

    func frame(in size: CGSize) -> CGRect {
        CGRect(x: x * size.width, y: y * size.height, width: w * size.width, height: h * size.height).insetBy(dx: -2, dy: -2)
    }
}

/** Une image ou un PDF, lu page par page.
    Shot (GatewayImages.swift) */
struct Picture {
    private let image: NSImage?
    private let document: PDFDocument?

    init?(_ data: Data) {
        document = data.starts(with: Data("%PDF".utf8)) ? PDFDocument(data: data) : nil
        image = document == nil ? NSImage(data: data) : nil
        if image == nil && document == nil { return nil }
    }

    var pages: Int { document?.pageCount ?? 1 }

    func page(_ number: Int) -> NSImage {
        guard let page = document?.page(at: number) else { return image ?? NSImage() }
        let size = page.bounds(for: .cropBox).size
        return page.thumbnail(of: NSSize(width: size.width * 2, height: size.height * 2), for: .cropBox)
    }
}

struct Shot: Identifiable {
    let id: Int
    let time, state, detail: String
    let small: NSImage
    let sent: Picture
    let before: Picture
    let spots: [Spot]
}

func readShots(_ json: Data) -> [Shot]? {
    guard let images = try? JSONDecoder().decode([SentImage].self, from: json) else { return nil }
    return images.enumerated().compactMap { index, image in
        guard let sent = Picture(image.sent), let before = image.before.flatMap(Picture.init) else { return nil }
        let time = Date(timeIntervalSince1970: image.at / 1000).formatted(.dateTime.hour().minute().locale(french))
        let hidden = (image.hidden ?? [:]).sorted { $0.value == $1.value ? $0.key < $1.key : $0.value > $1.value }
        let count = hidden.reduce(0) { $0 + $1.value }
        let state = count > 1 ? "\(count) passages masqués" : "1 passage masqué"
        let detail = hidden.map { "\($1) \($1 > 1 ? kinds[$0]?.many ?? $0 : kinds[$0]?.one ?? $0)" }.joined(separator: ", ")
        return Shot(id: index, time: image.kind == "PDF" ? "\(time), PDF" : time, state: state, detail: detail,
                    small: sent.page(0), sent: sent, before: before, spots: image.spots ?? [])
    }
}

@MainActor
final class Gallery: ObservableObject {
    @Published var shots: [Shot] = []
    @Published var chosen: Int?
    @Published var problem = ""

    init(preview: [Shot] = []) {
        shots = preview
        chosen = preview.first?.id
    }

    func refresh() async {
        let result = await gateway("images")
        let read = await Task.detached { result.status == 0 ? readShots(result.output) : nil }.value
        problem = read == nil ? String(decoding: result.output.prefix(200), as: UTF8.self) : ""
        shots = read ?? []
        chosen = shots.first?.id
    }
}

/** Corrige un passage : le rend lisible, ou le masque partout désormais.
    Comparison (GatewayImages.swift) */
struct Correction: View {
    let spot: Spot
    let close: () -> Void
    @State private var value: String
    @State private var result = ""
    @State private var done = false

    init(spot: Spot, close: @escaping () -> Void) {
        self.spot = spot
        self.close = close
        _value = State(initialValue: spot.value ?? "")
    }

    private var kind: String? { spot.kind?.isEmpty == false ? spot.kind : nil }
    private var trimmed: String { value.trimmingCharacters(in: .whitespacesAndNewlines) }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            if let kind {
                VStack(alignment: .leading, spacing: 4) {
                    Text(title(kind)).font(.subheadline).foregroundStyle(Theme.quiet)
                    Text(trimmed.isEmpty ? "Toujours masqué" : trimmed).font(.body.weight(.medium)).textSelection(.enabled)
                }
            } else {
                TextField("Valeur", text: $value, axis: .vertical).textFieldStyle(.roundedBorder).lineLimit(1...4).disabled(done)
            }
            if kind == nil || !trimmed.isEmpty {
                HStack(spacing: 12) {
                    if !result.isEmpty { Text(result).font(.subheadline).foregroundStyle(Theme.quiet) }
                    Spacer(minLength: 0)
                    if done {
                        Button("Fermer", action: close).keyboardShortcut(.defaultAction)
                    } else {
                        Button(kind == nil ? "Toujours masquer" : "Ne plus masquer…") { Task { await correct() } }.keyboardShortcut(.defaultAction).disabled(trimmed.isEmpty)
                    }
                }
            }
        }
        .padding(16).frame(width: 300)
    }

    private func title(_ kind: String) -> String {
        let name = kinds[kind]?.one ?? kind
        return name.prefix(1).uppercased() + name.dropFirst()
    }

    private func correct() async {
        let answer = kind == nil ? await gateway("hide", "--image", "--", trimmed) : await gateway("show", "--image", "--kind", kind ?? "", "--", trimmed)
        done = answer.status == 0
        result = done ? "À partir du prochain envoi" : String(decoding: answer.output.prefix(200), as: UTF8.self).replacingOccurrences(of: "privacy-gateway: ", with: "").trimmingCharacters(in: .whitespacesAndNewlines)
    }
}

/** Original à gauche du curseur, version envoyée à droite, à la même place. Un clic sur un passage ouvre sa correction.
    ShotView (GatewayImages.swift) */
private struct Comparison: View {
    let before, after: NSImage
    let spots: [Spot]
    @State private var split = 0.5
    @State private var hovered: Spot?
    @State private var chosen: Spot?
    @State private var sliding = false

    var body: some View {
        GeometryReader { area in
            let scale = min(1, area.size.width / after.size.width, area.size.height / after.size.height)
            let width = after.size.width * scale, height = after.size.height * scale
            ZStack(alignment: .topLeading) {
                Image(nsImage: after).resizable().frame(width: width, height: height)
                Image(nsImage: before).resizable().frame(width: width, height: height)
                    .mask(alignment: .leading) { Rectangle().frame(width: width * split) }
                tag("Avant").opacity(split > 0.15 ? 1 : 0)
                tag("Envoyée").frame(width: width, alignment: .trailing).opacity(split < 0.85 ? 1 : 0)
                Rectangle().fill(Theme.brand).frame(width: 2, height: height)
                    .overlay {
                        Image(systemName: "arrow.left.and.right").font(.system(size: 12, weight: .bold)).foregroundStyle(.white)
                            .frame(width: 28, height: 28).background(Theme.brand, in: Circle())
                    }
                    .offset(x: width * split - 1)
                if let spot = chosen ?? hovered {
                    let frame = spot.frame(in: CGSize(width: width, height: height))
                    RoundedRectangle(cornerRadius: 3, style: .continuous).fill(Theme.brand.opacity(0.2))
                        .overlay { RoundedRectangle(cornerRadius: 3, style: .continuous).strokeBorder(Theme.brand, lineWidth: 2) }
                        .frame(width: frame.width, height: frame.height)
                        .popover(isPresented: Binding { chosen == spot } set: { if !$0 { chosen = nil } }) { Correction(spot: spot) { chosen = nil } }
                        .offset(x: frame.minX, y: frame.minY)
                }
            }
            .frame(width: width, height: height)
            .contentShape(Rectangle())
            .onContinuousHover { phase in
                if case .active(let point) = phase { hovered = spot(at: point, in: CGSize(width: width, height: height)) } else { hovered = nil }
                (hovered == nil ? NSCursor.arrow : NSCursor.pointingHand).set()
            }
            .gesture(DragGesture(minimumDistance: 0)
                .onChanged { drag in
                    sliding = sliding || hypot(drag.translation.width, drag.translation.height) >= 4
                    if sliding { split = min(max(drag.location.x / width, 0), 1) }
                }
                .onEnded { drag in
                    if !sliding {
                        chosen = spot(at: drag.location, in: CGSize(width: width, height: height))
                        if chosen == nil { split = min(max(drag.location.x / width, 0), 1) }
                    }
                    sliding = false
                })
            .frame(width: area.size.width, height: area.size.height)
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Avant et après masquage").accessibilityValue("\(Int(split * 100)) % de l'original")
        .accessibilityAdjustableAction { split = min(max(split + ($0 == .increment ? 0.1 : -0.1), 0), 1) }
    }

    private func spot(at point: CGPoint, in size: CGSize) -> Spot? { spots.first { $0.frame(in: size).contains(point) } }

    private func tag(_ text: String) -> some View {
        Text(text).font(.subheadline.weight(.semibold)).foregroundStyle(.white)
            .padding(.horizontal, 8).padding(.vertical, 3).background(.black.opacity(0.7), in: Capsule()).padding(8)
    }
}

private struct ShotView: View {
    let shot: Shot
    @State private var page = 0

    var body: some View {
        let sent = shot.sent.page(page)
        VStack(spacing: 12) {
            Comparison(before: shot.before.page(page), after: sent, spots: shot.spots.filter { $0.page == page }).id(page)
            HStack {
                Text(shot.detail).lineLimit(2).textSelection(.enabled)
                Spacer(minLength: 12)
                if shot.sent.pages > 1 {
                    Stepper("Page \(page + 1) sur \(shot.sent.pages)", value: $page, in: 0...(shot.sent.pages - 1)).monospacedDigit().fixedSize()
                }
            }
        }
        .padding(Theme.gutter)
    }
}

/** Dernières images masquées, avant et après, lues dans la mémoire de la passerelle.
    ImagesDesk (GatewayImages.swift) */
struct ImagesView: View {
    @ObservedObject var gallery: Gallery

    var body: some View {
        if let shot = gallery.shots.first(where: { $0.id == gallery.chosen }) ?? gallery.shots.first {
            HStack(spacing: 0) {
                List(gallery.shots, selection: $gallery.chosen) { row($0) }
                    .listStyle(.inset).frame(width: 220)
                Divider()
                ShotView(shot: shot).id(shot.id)
            }
        } else {
            Text(gallery.problem.isEmpty ? "Aucune image masquée" : gallery.problem)
                .foregroundStyle(Theme.quiet).frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    private func row(_ shot: Shot) -> some View {
        HStack(spacing: 10) {
            Image(nsImage: shot.small).resizable().scaledToFill().frame(width: 48, height: 36)
                .clipShape(RoundedRectangle(cornerRadius: 5, style: .continuous)).accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 1) {
                Text(shot.time).font(.body.weight(.medium)).monospacedDigit()
                Text(shot.state).font(.subheadline).foregroundStyle(.secondary)
            }
            .lineLimit(1)
        }
        .padding(.vertical, 3)
        .accessibilityElement(children: .combine)
    }
}

/** Ouvre la fenêtre des images et la relit à chaque retour dessus.
    Panel (GatewayPanel.swift) */
@MainActor
final class ImagesDesk: NSObject, NSWindowDelegate {
    static let shared = ImagesDesk()
    private let gallery = Gallery()
    private var window: NSWindow?

    func open() {
        if window == nil {
            let made = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 1080, height: 700), styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false)
            made.title = "Images avant et après masquage"
            made.isReleasedWhenClosed = false
            made.contentMinSize = NSSize(width: 560, height: 360)
            made.contentView = NSHostingView(rootView: ImagesView(gallery: gallery))
            made.delegate = self
            made.center()
            window = made
        }
        NSApp.activate()
        window?.makeKeyAndOrderFront(nil)
    }

    func windowDidBecomeKey(_ notification: Notification) { Task { await gallery.refresh() } }

    func windowWillClose(_ notification: Notification) { gallery.shots = [] }
}
