// Guide kullanıcıya iznin nereden verileceğini oklu bir balonla gösterir: macOS sorusunun ya da Sistem Ayarları penceresinin yanında durur ve onu izler.
import AppKit

final class GuideBubble: NSView {
    enum Arrow { case left, up }
    static let size = NSSize(width: 330, height: 104)
    private static let tip: CGFloat = 18

    var arrow = Arrow.left { didSet { needsLayout = true; needsDisplay = true } }
    private let title = NSTextField(wrappingLabelWithString: "")
    private let text = NSTextField(wrappingLabelWithString: "")
    private let close = NSButton(title: "✕", target: nil, action: nil)
    private let onClose: () -> Void

    init(onClose: @escaping () -> Void) {
        self.onClose = onClose
        super.init(frame: NSRect(origin: .zero, size: Self.size))
        title.font = .systemFont(ofSize: 15, weight: .bold)
        text.font = .systemFont(ofSize: 13)
        close.isBordered = false
        close.font = .systemFont(ofSize: 13, weight: .bold)
        close.contentTintColor = .white
        close.target = self
        close.action = #selector(closed)
        close.setAccessibilityLabel("Kapat")
        for label in [title, text] { label.textColor = .white; label.isSelectable = false }
        [title, text, close].forEach(addSubview)
    }

    required init?(coder: NSCoder) { fatalError("kullanılmıyor") }

    @objc private func closed() { onClose() }

    func say(_ heading: String, _ body: String) {
        title.stringValue = heading
        text.stringValue = body
        needsLayout = true
    }

    private var body: NSRect {
        arrow == .left ? NSRect(x: Self.tip, y: 0, width: bounds.width - Self.tip, height: bounds.height) : NSRect(x: 0, y: 0, width: bounds.width, height: bounds.height - Self.tip)
    }

    override func layout() {
        super.layout()
        let area = body.insetBy(dx: 16, dy: 12)
        title.frame = NSRect(x: area.minX, y: area.maxY - 20, width: area.width - 24, height: 20)
        text.frame = NSRect(x: area.minX, y: area.minY, width: area.width, height: area.height - 26)
        close.frame = NSRect(x: area.maxX - 16, y: area.maxY - 20, width: 22, height: 20)
    }

    override func draw(_ dirtyRect: NSRect) {
        NSColor(red: 0.035, green: 0.455, blue: 0.125, alpha: 1).setFill() // panelin koyu yeşili
        NSBezierPath(roundedRect: body, xRadius: 12, yRadius: 12).fill()
        let point = NSBezierPath()
        switch arrow {
        case .left: // ucu sol üstte
            let y = bounds.maxY - 34
            point.move(to: NSPoint(x: 0, y: y))
            point.line(to: NSPoint(x: Self.tip + 1, y: y + 14))
            point.line(to: NSPoint(x: Self.tip + 1, y: y - 14))
        case .up: // ucu sağ üstte
            let x = bounds.maxX - 40
            point.move(to: NSPoint(x: x, y: bounds.maxY))
            point.line(to: NSPoint(x: x - 14, y: bounds.maxY - Self.tip - 1))
            point.line(to: NSPoint(x: x + 14, y: bounds.maxY - Self.tip - 1))
        }
        point.close()
        point.fill()
    }
}

final class Guide {
    // Place balonun neyin yanında duracağıdır.
    enum Place { case systemQuestion, settings }

    private let panel: NSPanel
    private var bubble: GuideBubble!
    private var timer: Timer?
    private var place = Place.settings
    private var started = Date()
    private var lastSeen: Date?

    init() {
        panel = NSPanel(contentRect: NSRect(origin: .zero, size: GuideBubble.size), styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: true)
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = true
        panel.level = .statusBar
        panel.hidesOnDeactivate = false
        panel.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary]
        bubble = GuideBubble { [weak self] in self?.hide() }
        panel.contentView = bubble
    }

    func show(_ place: Place, _ title: String, _ text: String) {
        self.place = place
        started = Date()
        lastSeen = nil
        bubble.say(title, text)
        timer?.invalidate()
        timer = Timer.scheduledTimer(withTimeInterval: 0.25, repeats: true) { [weak self] _ in self?.follow() }
        follow()
    }

    func hide() {
        timer?.invalidate()
        timer = nil
        panel.orderOut(nil)
    }

    private func follow() {
        switch place {
        case .systemQuestion:
            // macOS soruyu menü çubuğu olan ekranın sağ üstünde gösterir; balon onun altında durur.
            guard Date().timeIntervalSince(started) < 60, let screen = NSScreen.screens.first else { return hide() }
            bubble.arrow = .up
            move(to: NSPoint(x: screen.visibleFrame.maxX - GuideBubble.size.width - 16, y: screen.visibleFrame.maxY - 110 - GuideBubble.size.height))
        case .settings:
            guard let window = Self.settingsWindow() else {
                // Ayarlar henüz açılmadıysa beklenir; açılıp kapandıysa iş bitmiştir.
                panel.orderOut(nil)
                if Date().timeIntervalSince(lastSeen ?? started) > (lastSeen == nil ? 15 : 2) { hide() }
                return
            }
            lastSeen = Date()
            let screen = NSScreen.screens.first { $0.frame.intersects(window) } ?? NSScreen.main
            let row = window.maxY - Self.switchRow
            if window.maxX + GuideBubble.size.width < (screen?.visibleFrame.maxX ?? .infinity) {
                bubble.arrow = .left
                move(to: NSPoint(x: window.maxX - 6, y: row + 34 - GuideBubble.size.height))
            } else { // sağda yer yok: anahtarın altında, pencerenin içinde
                bubble.arrow = .up
                move(to: NSPoint(x: window.maxX - GuideBubble.size.width - 4, y: row - 22 - GuideBubble.size.height))
            }
        }
    }

    // switchRow "Bildirimlere izin ver" satırının pencerenin üstüne uzaklığıdır (macOS 26 düzeni).
    private static let switchRow: CGFloat = 92

    private func move(to origin: NSPoint) {
        panel.setFrameOrigin(origin)
        if !panel.isVisible { panel.orderFrontRegardless() }
    }

    // settingsWindow Sistem Ayarları penceresinin yeridir. Yalnız konum ve sahip okunur; ekran kaydı izni gerekmez.
    static func settingsWindow() -> NSRect? {
        guard let app = NSRunningApplication.runningApplications(withBundleIdentifier: "com.apple.systempreferences").first,
              let top = NSScreen.screens.first?.frame.maxY,
              let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] else { return nil }
        return list.compactMap { info -> NSRect? in
            guard info[kCGWindowOwnerPID as String] as? pid_t == app.processIdentifier, info[kCGWindowLayer as String] as? Int == 0,
                  let raw = info[kCGWindowBounds as String] as? NSDictionary, let box = CGRect(dictionaryRepresentation: raw), box.width > 400, box.height > 300 else { return nil }
            return NSRect(x: box.minX, y: top - box.maxY, width: box.width, height: box.height) // CoreGraphics yukarıdan, AppKit aşağıdan ölçer
        }.first
    }
}
