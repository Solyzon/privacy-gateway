import SwiftUI

struct Question: Decodable {
    let title: String
    let detail: String?
    let note, yes: String
    let lengths: [String]?
    let chosen: String?
}

private struct Answer: Encodable {
    let ok: Bool
    let length: String
}

private let lengthNames = ["15m": "15 min", "1h": "1 heure", "session": "Toute la session"]

/** Demande de confirmation d'une commande de la passerelle, sous l'icône de la barre des menus.
    ConsentDesk (GatewayConsent.swift) */
struct ConsentView: View {
    let question: Question
    let answer: (Bool, String) -> Void
    @State private var length: String

    init(question: Question, answer: @escaping (Bool, String) -> Void) {
        self.question = question
        self.answer = answer
        _length = State(initialValue: question.chosen ?? "")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 10) {
                Image(systemName: "eye.trianglebadge.exclamationmark.fill").font(.system(size: 20, weight: .medium))
                    .foregroundStyle(.orange).frame(height: 24).accessibilityHidden(true)
                Text(question.title).font(.title3.bold())
            }
            if let detail = question.detail {
                Text(detail).font(.body.weight(.medium)).textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true).modifier(Card())
            }
            if let lengths = question.lengths, !lengths.isEmpty {
                Picker("Durée", selection: $length) {
                    ForEach(lengths, id: \.self) { Text(lengthNames[$0] ?? $0).tag($0) }
                }
                .pickerStyle(.segmented).labelsHidden().accessibilityLabel("Durée")
            }
            Text(question.note).font(.subheadline).foregroundStyle(Theme.quiet).fixedSize(horizontal: false, vertical: true)
            HStack(spacing: 8) {
                Button { answer(false, length) } label: { Text("Refuser").frame(maxWidth: .infinity) }
                    .keyboardShortcut(.cancelAction)
                Button { answer(true, length) } label: { Text(question.yes).frame(maxWidth: .infinity) }
                    .buttonStyle(.borderedProminent).tint(.orange)
            }
            .controlSize(.large)
        }
        .padding(Theme.gutter)
        .frame(width: Theme.width)
    }
}

private final class ConsentPanel: NSPanel {
    override var canBecomeKey: Bool { true }
}

/** Va chercher les questions posées par la commande et en montre une seule à la fois.
    GatewayBar (GatewayBar.swift) */
@MainActor
final class ConsentDesk {
    private let folder = userHome.appendingPathComponent(".solyzon/privacy-gateway/consent")
    private var watcher: DispatchSourceFileSystemObject?
    private var known: Set<String> = []
    private var waiting: [(connection: Int32, question: Question)] = []
    private var shown: (connection: Int32, panel: NSPanel)?

    func start() {
        try? FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        let descriptor = open(folder.path, O_EVTONLY)
        guard descriptor >= 0 else { return }
        let source = DispatchSource.makeFileSystemObjectSource(fileDescriptor: descriptor, eventMask: .write, queue: .main)
        source.setEventHandler { [weak self] in MainActor.assumeIsolated { self?.look() } }
        source.setCancelHandler { close(descriptor) }
        source.resume()
        watcher = source
        look()
    }

    private func look() {
        let found = Set((try? FileManager.default.contentsOfDirectory(atPath: folder.path))?.filter { $0.hasSuffix(".sock") } ?? [])
        let fresh = found.subtracting(known)
        known = found
        for name in fresh {
            let path = folder.appendingPathComponent(name).path
            DispatchQueue.global(qos: .userInitiated).async {
                guard let connection = connectLocal(path) else { return }
                guard let line = readLine(from: connection), let question = try? JSONDecoder().decode(Question.self, from: line) else {
                    close(connection)
                    return
                }
                DispatchQueue.main.async { self.receive(connection, question) }
                // La commande ferme la prise quand elle n'attend plus.
                _ = readLine(from: connection)
                DispatchQueue.main.async { self.finish(connection) }
            }
        }
    }

    private func receive(_ connection: Int32, _ question: Question) {
        waiting.append((connection, question))
        showNext()
    }

    private func finish(_ connection: Int32) {
        waiting.removeAll { $0.connection == connection }
        if let current = shown, current.connection == connection {
            current.panel.orderOut(nil)
            shown = nil
        }
        close(connection)
        showNext()
    }

    private func showNext() {
        guard shown == nil, !waiting.isEmpty else { return }
        let next = waiting.removeFirst()
        let view = ConsentView(question: next.question) { [weak self] ok, length in
            guard var data = try? JSONEncoder().encode(Answer(ok: ok, length: length)) else { return }
            data.append(0x0A)
            _ = data.withUnsafeBytes { write(next.connection, $0.baseAddress, $0.count) }
            self?.shown?.panel.orderOut(nil)
        }
        let panel = ConsentPanel(contentRect: .zero, styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: false)
        let back = NSVisualEffectView()
        back.material = .popover
        back.state = .active
        back.wantsLayer = true
        back.layer?.cornerRadius = Theme.radius
        back.layer?.masksToBounds = true
        let content = NSHostingView(rootView: view)
        content.translatesAutoresizingMaskIntoConstraints = false
        back.addSubview(content)
        NSLayoutConstraint.activate([
            content.topAnchor.constraint(equalTo: back.topAnchor), content.bottomAnchor.constraint(equalTo: back.bottomAnchor),
            content.leadingAnchor.constraint(equalTo: back.leadingAnchor), content.trailingAnchor.constraint(equalTo: back.trailingAnchor),
        ])
        panel.contentView = back
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = true
        panel.level = .statusBar
        panel.hidesOnDeactivate = false
        panel.isReleasedWhenClosed = false
        panel.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary]
        panel.setContentSize(content.fittingSize)
        panel.setFrameOrigin(place(panel.frame.size))
        shown = (next.connection, panel)
        panel.orderFrontRegardless()
        NSAccessibility.post(element: panel, notification: .created)
    }

    private func place(_ size: NSSize) -> NSPoint {
        let icon = NSApp.windows.first { $0.className.contains("StatusBar") && $0.frame.width > 0 }
        let screen = (icon?.screen ?? NSScreen.main)?.visibleFrame ?? .zero
        let middle = icon.map { $0.frame.midX } ?? screen.maxX
        let left = min(max(middle - size.width / 2, screen.minX + 8), screen.maxX - size.width - 8)
        return NSPoint(x: left, y: screen.maxY - size.height - 6)
    }
}

private func connectLocal(_ path: String) -> Int32? {
    var address = sockaddr_un()
    address.sun_family = sa_family_t(AF_UNIX)
    let bytes = Array(path.utf8)
    guard bytes.count < MemoryLayout.size(ofValue: address.sun_path) else { return nil }
    withUnsafeMutableBytes(of: &address.sun_path) { $0.copyBytes(from: bytes) }
    let connection = socket(AF_UNIX, SOCK_STREAM, 0)
    guard connection >= 0 else { return nil }
    var quiet: Int32 = 1
    setsockopt(connection, SOL_SOCKET, SO_NOSIGPIPE, &quiet, socklen_t(MemoryLayout<Int32>.size))
    let size = socklen_t(MemoryLayout<sockaddr_un>.size)
    let joined = withUnsafePointer(to: &address) { $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { connect(connection, $0, size) } }
    guard joined == 0 else {
        close(connection)
        return nil
    }
    return connection
}

private func readLine(from connection: Int32) -> Data? {
    var line = Data(), byte: UInt8 = 0
    while line.count < 1 << 16 {
        guard read(connection, &byte, 1) == 1 else { return nil }
        if byte == 0x0A { return line }
        line.append(byte)
    }
    return nil
}
