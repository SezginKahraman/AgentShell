// Island ekranın çentiğinde duran izin adasıdır: bir ajan izin bekleyince çentiğin iki yanı açılır, üstüne gelince isteğin kendisi ve düğmeleri iner.
// Klavyeyi ve öndeki uygulamayı hiç değiştirmez: kullanıcı VS Code'da yazarken gelir, fareyle cevaplanır, yazdığı yerden devam eder.
import AppKit
import SwiftUI

// Ask panelden cevaplanabilen tek bir izin isteğidir (internal/runtime PermissionAsk).
struct Ask: Decodable, Identifiable, Equatable {
    let id: String
    let tool: String
    let note: String?
    let text: String
    let extra: String?
    let hidden: String?
    let stopped: Bool?
    let dir: String?
    let helper: Bool?
    // Bunlar sohbetindir, istekle birlikte gelmez.
    var who = ""
    var item: String?

    enum CodingKeys: String, CodingKey { case id, tool, note, text, extra, hidden, stopped, dir, helper }

    // Sunucu adı da görünür: aynı araç prod ve stage sunucusunda olabilir.
    var toolName: String {
        let parts = tool.components(separatedBy: "__")
        return parts.count > 2 && parts[0] == "mcp" ? "\(parts[1]) · \(parts.dropFirst(2).joined(separator: "__"))" : tool
    }
}

// asks Meydan yanıtındaki bekleyen istekleri, en uzun bekleyen sohbet üstte olacak şekilde toplar.
func asks(from data: Data) -> [Ask]? {
    struct Lounge: Decodable { let members: [Member]? }
    struct Member: Decodable {
        let nickname: String
        let work_item: String?
        let state: String
        let state_since: String?
        let last_event_at: String
        let approval: Approval?
    }
    struct Approval: Decodable { let requests: [Ask]? }
    guard let lounge = try? JSONDecoder().decode(Lounge.self, from: data) else { return nil }
    return (lounge.members ?? []).filter { $0.state == "needs_approval" }.sorted { ($0.state_since ?? $0.last_event_at) < ($1.state_since ?? $1.last_event_at) }.flatMap { member in
        (member.approval?.requests ?? []).map { ask in
            var ask = ask
            ask.who = member.nickname
            ask.item = member.work_item
            return ask
        }
    }
}

final class IslandModel: ObservableObject {
    // peek yeni istek gelince adın kısa süre çentiğin altında görünmesidir.
    enum Stage { case resting, peek, open }

    @Published var stage = Stage.resting
    @Published var asks: [Ask] = []
    @Published var currentID: String?
    // ready düğmelerin açık olduğunu söyler: her istek görününce okunacak kadar bekler, çift tık sonrakine izin vermesin.
    @Published var ready = false
    @Published var busy = false
    @Published var note = ""
    @Published var failed = false
    @Published var notch = NSSize(width: 185, height: 32)

    var current: Ask? { asks.first { $0.id == currentID } }

    var decide: (Bool) -> Void = { _ in }
    var skip: () -> Void = {}
    var openPanel: () -> Void = {}
}

private let ink = Color.white, soft = Color.white.opacity(0.62), green = Color(red: 0.2, green: 0.78, blue: 0.35), red = Color(red: 1, green: 0.42, blue: 0.4), amber = Color(red: 1, green: 0.78, blue: 0.35)
private let codeFont = NSFont.monospacedSystemFont(ofSize: 13, weight: .regular)
let islandWidth: CGFloat = 560, wing: CGFloat = 46
private let inset: CGFloat = 22, codeInset: CGFloat = 10, codeMax: CGFloat = 230

// IslandShape üst kenarı ekrana yapışık, alt köşeleri yuvarlak siyah gövdedir.
private struct IslandShape: Shape {
    var radius: CGFloat
    func path(in rect: CGRect) -> Path {
        let r = min(radius, rect.height / 2)
        var path = Path()
        path.move(to: CGPoint(x: rect.minX, y: rect.minY))
        path.addLine(to: CGPoint(x: rect.maxX, y: rect.minY))
        path.addLine(to: CGPoint(x: rect.maxX, y: rect.maxY - r))
        path.addQuadCurve(to: CGPoint(x: rect.maxX - r, y: rect.maxY), control: CGPoint(x: rect.maxX, y: rect.maxY))
        path.addLine(to: CGPoint(x: rect.minX + r, y: rect.maxY))
        path.addQuadCurve(to: CGPoint(x: rect.minX, y: rect.maxY - r), control: CGPoint(x: rect.minX, y: rect.maxY))
        path.closeSubpath()
        return path
    }
}

private struct IslandButton: ButtonStyle {
    let fill: Color, text: Color
    @Environment(\.isEnabled) private var enabled
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.font(.system(size: 15, weight: .semibold)).foregroundColor(text).padding(.horizontal, 16).frame(height: 36)
            .background(RoundedRectangle(cornerRadius: 10).fill(fill)).opacity(enabled ? configuration.isPressed ? 0.75 : 1 : 0.4).contentShape(Rectangle())
    }
}

// AskCard isteğin kendisidir. Düğmeler hep en altta durur: sıradaki istek kısa da olsa imlecin altından kaçmazlar.
struct AskCard: View {
    @ObservedObject var model: IslandModel
    let ask: Ask

    private var codeHeight: CGFloat {
        let size = NSSize(width: islandWidth - 2 * inset - 2 * codeInset, height: .greatestFiniteMagnitude)
        return ceil((ask.text as NSString).boundingRect(with: size, options: [.usesLineFragmentOrigin, .usesFontLeading], attributes: [.font: codeFont]).height) + 2 * codeInset
    }

    var body: some View {
        let height = codeHeight
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Text(ask.who).font(.system(size: 16, weight: .bold)).foregroundColor(ink).lineLimit(1)
                if let item = ask.item { Text(item).font(.system(size: 12, weight: .semibold)).foregroundColor(soft).padding(.horizontal, 7).padding(.vertical, 2).background(Capsule().fill(Color.white.opacity(0.12))) }
                Spacer(minLength: 0)
                if model.asks.count > 1 {
                    Button { model.skip() } label: { Text("Sıradaki · \(model.asks.count) istek").font(.system(size: 13, weight: .medium)).foregroundColor(soft).contentShape(Rectangle()) }.buttonStyle(.plain).disabled(model.busy)
                }
            }
            Text("\(ask.toolName) için \(ask.helper == true ? "alt ajan " : "")izin istiyor").font(.system(size: 14, weight: .medium)).foregroundColor(ink)
            if ask.stopped == true { small("Claude Code'un otomatik kontrolü bunu durdurdu. İzin verirsen çalışır.", amber) }
            if let note = ask.note, !note.isEmpty { small(note, soft) }
            ScrollView { Text(ask.text).font(Font(codeFont)).foregroundColor(ink).frame(maxWidth: .infinity, alignment: .leading).padding(codeInset) }
                .id(ask.id).scrollIndicators(.visible).frame(height: min(height, codeMax)).background(RoundedRectangle(cornerRadius: 9).fill(Color.white.opacity(0.1)))
            if height > codeMax { small("Komutun devamı var, aşağı kaydır.", amber) }
            if let hidden = ask.hidden, !hidden.isEmpty { small(hidden, amber) }
            if let extra = ask.extra, !extra.isEmpty { small("Ayarlar: \(extra)", soft) }
            if let dir = ask.dir, !dir.isEmpty { small("Klasör: \((dir as NSString).abbreviatingWithTildeInPath)", soft) }
            if !model.note.isEmpty { small(model.note, model.failed ? red : amber) }
            Spacer(minLength: 0)
            HStack(spacing: 10) {
                Button("İzin ver") { model.decide(true) }.buttonStyle(IslandButton(fill: green, text: .black)).disabled(!model.ready || model.busy)
                Button("Reddet") { model.decide(false) }.buttonStyle(IslandButton(fill: Color.white.opacity(0.14), text: red)).disabled(!model.ready || model.busy)
                Spacer(minLength: 0)
                Button { model.openPanel() } label: { Text("Panelde aç").font(.system(size: 14, weight: .medium)).foregroundColor(soft).frame(height: 36).contentShape(Rectangle()) }.buttonStyle(.plain)
            }
        }
        .padding(.horizontal, inset).padding(.top, 6).padding(.bottom, 16)
    }

    private func small(_ text: String, _ color: Color) -> some View {
        Text(text).font(.system(size: 13)).foregroundColor(color).lineLimit(3).fixedSize(horizontal: false, vertical: true)
    }
}

private struct Hand: View {
    @State private var dim = false
    var body: some View {
        Image(systemName: "hand.raised.fill").font(.system(size: 14, weight: .bold)).foregroundColor(red).opacity(dim ? 0.35 : 1).onAppear {
            guard !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion else { return }
            withAnimation(.easeInOut(duration: 0.7).repeatForever(autoreverses: true)) { dim = true }
        }
    }
}

struct IslandView: View {
    @ObservedObject var model: IslandModel

    var body: some View {
        VStack(spacing: 0) {
            // Çentiğin iki yanı: solda işaret, sağda kaç istek olduğu.
            HStack(spacing: 0) {
                // Yanıp sönme yalnız istek beklerken çalışır; görünmeyen adada durur.
                ZStack { if !model.asks.isEmpty { Hand() } }.frame(width: wing)
                Spacer(minLength: 0)
                Text("\(model.asks.count)").font(.system(size: 14, weight: .bold).monospacedDigit()).foregroundColor(ink).frame(width: wing)
            }.frame(height: model.notch.height)
            if let ask = model.current {
                if model.stage == .open { AskCard(model: model, ask: ask).transition(.opacity) }
                if model.stage == .peek { Text("\(ask.who) izin istiyor").font(.system(size: 14, weight: .semibold)).foregroundColor(ink).lineLimit(1).padding(.horizontal, 16).frame(height: 32).transition(.opacity) }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        .background(Color.black).clipShape(IslandShape(radius: model.stage == .open ? 22 : 12))
        .accessibilityElement(children: .contain).accessibilityLabel("İzin bekleyen ajanlar")
    }
}

// IslandPanel hiç anahtar pencere olmaz ve menü çubuğunun üstünde kalır.
private final class IslandPanel: NSPanel {
    override var canBecomeKey: Bool { false }
    override var canBecomeMain: Bool { false }
    override func constrainFrameRect(_ frame: NSRect, to screen: NSScreen?) -> NSRect { frame }
}

private final class IslandHost: NSHostingView<IslandView> {
    override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true } // pencere öne geçmeden ilk tık düğmeye gider
}

final class Island {
    static let readDelay = 1.5, peekTime = 5.0
    let model = IslandModel()
    let panel: NSPanel
    private let host: IslandHost
    private var hovering = false
    private var lookTimer: Timer?, hoverTimer: Timer?, peekTimer: Timer?, readTimer: Timer?
    // held cevap yoldayken gelen listedir: o sırada ada değişmez, tanıtma sorusunun kodu ekranda kalsın.
    private var held: [Ask]?
    // tall ada açıkken ulaştığı yüksekliktir: sıradaki istek kısaysa ada küçülüp imlecin altından çekilmesin.
    private var tall: CGFloat = 0

    // send cevabı gönderir; hata metni ya da nil ile döner.
    init(send: @escaping (Ask, Bool, @escaping (String?) -> Void) -> Void, openPanel: @escaping () -> Void) {
        panel = IslandPanel(contentRect: .zero, styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: false)
        host = IslandHost(rootView: IslandView(model: model))
        host.sizingOptions = []
        panel.contentView = host
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = false
        panel.level = NSWindow.Level(rawValue: NSWindow.Level.mainMenu.rawValue + 3)
        panel.collectionBehavior = [.canJoinAllSpaces, .stationary, .fullScreenAuxiliary, .ignoresCycle]
        panel.hidesOnDeactivate = false
        panel.isReleasedWhenClosed = false
        model.decide = { [weak self] allow in
            guard let self, let ask = self.model.current, self.model.ready, !self.model.busy else { return }
            self.model.busy = true
            self.say("")
            send(ask, allow) { [weak self] error in
                guard let self else { return }
                self.model.busy = false
                let latest = self.held ?? self.model.asks
                self.held = nil
                self.update(error == nil ? latest.filter { $0.id != ask.id } : latest)
                if let error, self.model.currentID == ask.id { self.say(error, failed: true) }
                if !self.hovering { self.hover(false) }
            }
        }
        model.skip = { [weak self] in
            guard let self, let at = self.model.asks.firstIndex(where: { $0.id == self.model.currentID }) else { return }
            self.show(self.model.asks[(at + 1) % self.model.asks.count])
        }
        model.openPanel = { [weak self] in self?.close(); openPanel() }
        NotificationCenter.default.addObserver(forName: NSApplication.didChangeScreenParametersNotification, object: nil, queue: .main) { [weak self] _ in self?.place(animated: false) }
    }

    // say adanın içinde bir satır gösterir: hata ya da Mac'teki tanıtma sorusunun kodu.
    func say(_ text: String, failed: Bool = false) {
        model.note = text
        model.failed = failed
        place(animated: true)
    }

    // release yanıtı gelmeyecek cevabı bırakır: panel yeniden yüklendi.
    func release() {
        guard model.busy else { return }
        model.busy = false
        update(held ?? model.asks)
        held = nil
    }

    // update bekleyen istekleri yeniler. Açık istek cevaplanana kadar yerinde kalır; yeni gelen istek kendini kısa süre gösterir.
    func update(_ asks: [Ask]) {
        if model.busy {
            held = asks
            return
        }
        let known = Set(model.asks.map(\.id)), fresh = asks.first { !known.contains($0.id) }
        guard asks != model.asks else { return }
        model.asks = asks
        guard let first = asks.first else {
            lookTimer?.invalidate()
            lookTimer = nil
            hovering = false
            hoverTimer?.invalidate()
            close()
            panel.orderOut(nil)
            return
        }
        if model.current == nil { show(first) }
        if let fresh, model.stage != .open {
            show(fresh)
            peek()
        }
        place(animated: true)
        panel.orderFrontRegardless()
        if lookTimer == nil { lookTimer = Timer.scheduledTimer(withTimeInterval: 0.1, repeats: true) { [weak self] _ in self?.look() } }
    }

    // look imlecin adanın üstünde olup olmadığına bakar; yalnız ada görünürken çalışır. Öndeki uygulama başkasıyken pencereye imleç olayı geleceği kesin değildir.
    private func look() {
        let inside = panel.frame.insetBy(dx: 0, dy: -1).contains(NSEvent.mouseLocation) // ekranın en üst satırı da sayılır
        if inside != hovering { hover(inside) }
    }

    private func show(_ ask: Ask) {
        guard model.currentID != ask.id else { return }
        model.currentID = ask.id
        model.note = ""
        startReading()
        place(animated: true)
    }

    private func startReading() {
        readTimer?.invalidate()
        model.ready = false
        guard model.stage == .open else { return }
        readTimer = Timer.scheduledTimer(withTimeInterval: Self.readDelay, repeats: false) { [weak self] _ in self?.model.ready = true }
    }

    private func peek() {
        model.stage = .peek
        peekTimer?.invalidate()
        peekTimer = Timer.scheduledTimer(withTimeInterval: Self.peekTime, repeats: false) { [weak self] _ in
            guard let self, self.model.stage == .peek else { return }
            self.model.stage = .resting
            self.place(animated: true)
        }
    }

    // hover imleç menü çubuğundan geçerken adayı açmaz, kenardan bir an taşınca da kapatmaz.
    private func hover(_ inside: Bool) {
        hovering = inside
        hoverTimer?.invalidate()
        hoverTimer = Timer.scheduledTimer(withTimeInterval: inside ? 0.12 : 0.4, repeats: false) { [weak self] _ in
            guard let self else { return }
            if inside { self.open() } else if !self.model.busy { self.close() }
        }
    }

    func open() {
        guard model.current != nil, model.stage != .open else { return }
        model.stage = .open
        startReading()
        place(animated: true)
    }

    func close() {
        tall = 0
        guard model.stage != .resting else { return }
        model.stage = .resting
        model.ready = false
        readTimer?.invalidate()
        place(animated: true)
    }

    // place adayı çentiğe oturtur. Çentikli ekran yoksa ana ekranın üst ortasında aynı boyda durur.
    private func place(animated: Bool) {
        guard let screen = NSScreen.screens.first(where: { $0.safeAreaInsets.top > 0 }) ?? NSScreen.screens.first, let ask = model.current else { return }
        if screen.safeAreaInsets.top > 0, let left = screen.auxiliaryTopLeftArea, let right = screen.auxiliaryTopRightArea {
            model.notch = NSSize(width: right.minX - left.maxX, height: screen.safeAreaInsets.top)
        } else {
            model.notch = NSSize(width: 120, height: max(screen.frame.maxY - screen.visibleFrame.maxY, 28))
        }
        var size = NSSize(width: model.notch.width + 2 * wing, height: model.notch.height)
        switch model.stage {
        case .resting: break
        case .peek: size = NSSize(width: max(size.width, 340), height: size.height + 36)
        case .open:
            let card = NSHostingView(rootView: AskCard(model: model, ask: ask).frame(width: islandWidth))
            tall = max(tall, card.fittingSize.height)
            size = NSSize(width: islandWidth, height: size.height + tall)
        }
        let frame = NSRect(x: (screen.frame.midX - size.width / 2).rounded(), y: screen.frame.maxY - size.height, width: size.width, height: size.height)
        // Süresi sıfır olan da animasyondan geçer: yoksa süren bir animasyon sonradan eski boya döndürür.
        let still = !animated || !panel.isVisible || NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
        NSAnimationContext.runAnimationGroup { context in
            context.duration = still ? 0 : 0.24
            context.timingFunction = CAMediaTimingFunction(controlPoints: 0.2, 0.9, 0.3, 1)
            panel.animator().setFrame(frame, display: true)
        }
    }
}
