// Island ekranın çentiğindeki adadır: kullanıcıdan bir şey bekleyen iş olunca çentiğin iki yanı açılır, üstüne gelince işin kendisi ve düğmeleri iner.
// Öndeki uygulamayı hiç değiştirmez: kullanıcı VS Code'da yazarken gelir, fareyle cevaplanır, yazdığı yerden devam eder. Klavyeyi yalnız cevap kutusuna tıklanınca alır.
import AppKit
import ImageIO
import SwiftUI

// Ask kullanıcıdan bir şey bekleyen tek bir iştir (internal/runtime UserAsk). Sırayı sunucu verir.
struct Ask: Decodable, Identifiable, Equatable {
    enum Kind: String, Decodable { case permission, window, question, reply, reminder, followUps = "follow_ups", reviews }

    struct Permission: Decodable, Equatable {
        let tool: String
        let note, extra, hidden, dir: String?
        let text: String
        let stopped, helper: Bool?

        // Sunucu adı da görünür: aynı araç prod ve stage sunucusunda olabilir.
        var toolName: String {
            let parts = tool.components(separatedBy: "__")
            return parts.count > 2 && parts[0] == "mcp" ? "\(parts[1]) · \(parts.dropFirst(2).joined(separator: "__"))" : tool
        }
    }

    struct Reply: Decodable, Equatable {
        struct Sent: Decodable, Equatable { let id: Int; let at, by, text: String }
        let status, updated_at: String
        let channel, thread_ts, draft, note: String?
        let recent: [Sent]?

        // editable onaylanmamış karttır; onaylanan yalnız geri alınır.
        var editable: Bool { status != "approved" }
        // revisable ajanın düzeltebileceği karttır; gönderilmekte takılan düzelttirilmez (internal/runtime/reply.go DecideReply).
        var revisable: Bool { status == "ready" || status == "failed" }
        // known kullanıcının kartta gördüğü son gönderimdir: görmediği bir mesaj gittiyse sunucu onayı geri çevirir.
        var known: Int { recent?.map(\.id).max() ?? 0 }
        var approve: String { known > 0 ? "Yine de gönder" : status == "ready" ? "Onayla ve gönder" : "Yeniden gönder" }
        // problem kartın neden bekletildiğidir (web/src/loungeReplies.tsx replyStateText).
        var problem: String? {
            switch status {
            case "failed": return "Gönderilemedi: \(note ?? "")"
            case "sending": return "Slack ajanı aldı ama sonucu bildirmedi. Slack'e bak; gitmediyse yeniden gönder."
            case "approved": return "Onayladın ama Slack ajanı almadı. Slack sohbetinin açık ve beklemede olduğuna bak."
            default: return nil
            }
        }
        // written bu konuşmaya kart beklerken yazılanlardır; en yenisi üstte, kaydırmadan görünsün.
        var written: String {
            (recent ?? []).reversed().map { sent in
                let at = ISO8601DateFormatter().date(from: sent.at.replacingOccurrences(of: "\\.\\d+", with: "", options: .regularExpression))
                return "\(at.map { DateFormatter.localizedString(from: $0, dateStyle: .none, timeStyle: .short) } ?? "") \(sent.by): \(sent.text)"
            }.joined(separator: "\n\n")
        }
    }

    // Detail düğmeden önce okunması gerekendir: durdurulan Slack mesajı ya da izin için sohbete yazılacak cümle (say).
    struct Detail: Decodable, Equatable {
        let earlier, now, say: String?
        let options: [String]
    }

    struct Review: Decodable, Equatable {
        let url, ref, title, sha: String
        let author, score, note: String?
        let approvals: Int
        let conflict: Bool?
    }

    struct FollowUp: Decodable, Equatable {
        let id: Int
        let key, question: String
        let result: String?
    }

    // Row listeli kartın bir satırıdır. link dış adres ya da panel yoludur; path ve body satırı kapatan istektir.
    struct Row: Equatable, Identifiable {
        let id, head, meta, title, note, link, path: String
        let body: [String: String]
        var warn = false
    }

    var rows: [Row]? {
        if let reviews {
            return reviews.map { review in
                let meta = [review.author, review.score, URL(string: review.url)?.host].compactMap { $0?.isEmpty == false ? $0 : nil }.joined(separator: " · ")
                return Row(id: review.url, head: review.ref, meta: meta, title: review.title, note: (review.conflict == true ? "Çakışma var. " : "") + "\(review.approvals) onay var. " + (review.note ?? ""), link: review.url, path: "/api/reviews/seen", body: ["url": review.url, "sha": review.sha], warn: review.conflict == true)
            }
        }
        return follow_ups?.map { Row(id: "\($0.id)", head: $0.key, meta: "", title: $0.result?.isEmpty == false ? $0.result! : $0.question, note: "", link: "/work-items/\($0.key)", path: "/api/follow-ups/\($0.id)/done", body: [:]) }
    }

    // without satırı düşmüş hâlidir; satır kalmadıysa nil.
    func without(_ row: Row) -> Ask? {
        var ask = self
        ask.reviews = reviews?.filter { $0.url != row.id }
        ask.follow_ups = follow_ups?.filter { "\($0.id)" != row.id }
        return ask.rows?.isEmpty == true ? nil : ask
    }

    let id: String
    let kind: Kind
    let ref: String?
    let who, text: String
    let work_item, session_id, place: String?
    let panel: String
    let urgent: Bool?
    let options: [String]?
    let detail: Detail?
    let permission: Permission?
    let reply: Reply?
    var reviews: [Review]?
    var follow_ups: [FollowUp]?

    // choices sorunun düğmeleridir; hiç gelmediyse sunucu eskidir ve soru panelde okunur.
    var choices: [String]? { options ?? detail?.options }
    // writable burada yazılabilen iştir.
    var writable: Bool { kind == .question && choices != nil || reply?.editable == true }

    // headline adanın kısa süre gösterdiği satırdır.
    var headline: String {
        switch kind {
        case .permission: return "\(who) izin istiyor"
        case .window, .question: return "\(who) sana soruyor"
        case .reply: return "\(who): Slack cevabı hazır"
        default: return text
        }
    }
}

// Answer kullanıcının adadan verdiği cevaptır.
enum Answer: Equatable {
    case allow(Bool)
    case option(String)
    // send Slack'e gidecek son metindir.
    case send(String)
    case reject
    // revise taslağı ajana geri yollar: note ne değişeceği, text kutudaki metindir.
    case revise(note: String, text: String)
    case done
    case snooze
    case close(Ask.Row)

    // applied cevap ulaştıktan sonra listenin hâlidir: listeli karttan yalnız kapatılan satır düşer.
    func applied(to asks: [Ask], id: String) -> [Ask] {
        guard case .close(let row) = self else { return asks.filter { $0.id != id } }
        return asks.compactMap { $0.id == id ? $0.without(row) : $0 }
    }
}

// asks sunucunun yanıtındaki bekleyen işlerdir.
func asks(from data: Data) -> [Ask]? {
    struct Waiting: Decodable { let asks: [Ask] }
    return (try? JSONDecoder().decode(Waiting.self, from: data))?.asks
}

// Pasted panodan gelen dosyadır.
struct Pasted {
    static let limit = 25 << 20, most = 10
    // board kullanıcının panosudur; deneme programı kendininkini verir.
    static var board = NSPasteboard.general
    let name: String, data: Data

    // read panodaki dosyalardır: Finder'dan kopyalananlar ya da bir görsel. Excel ve Word yazının yanına resmini de koyar: orada istenen yazıdır.
    static func read() -> [Pasted]? {
        if let urls = board.readObjects(forClasses: [NSURL.self], options: [.urlReadingFileURLsOnly: true]) as? [URL], !urls.isEmpty {
            // Büyük ve sınırdan sonraki dosya okunmadan boş gelir, attach onu söyler.
            return urls.enumerated().map { at, url in
                let size = (try? url.resourceValues(forKeys: [.fileSizeKey]))?.fileSize ?? .max
                return Pasted(name: url.lastPathComponent, data: at < most && size <= limit ? (try? Data(contentsOf: url, options: .mappedIfSafe)) ?? Data() : Data())
            }
        }
        guard board.string(forType: .string)?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty != false,
              let png = board.data(forType: .png) ?? board.data(forType: .tiff).flatMap({ NSBitmapImageRep(data: $0)?.representation(using: .png, properties: [:]) }) else { return nil }
        return [Pasted(name: "image.png", data: png)]
    }

    // thumbnail kutunun altındaki küçük resimdir; görsel değilse nil. Aslı bellekte tutulmaz.
    var thumbnail: NSImage? {
        let options = [kCGImageSourceCreateThumbnailFromImageAlways: true, kCGImageSourceCreateThumbnailWithTransform: true, kCGImageSourceThumbnailMaxPixelSize: 144] as CFDictionary
        return CGImageSourceCreateWithData(data as CFData, nil).flatMap { CGImageSourceCreateThumbnailAtIndex($0, 0, options) }.map { NSImage(cgImage: $0, size: .zero) }
    }

}

final class IslandModel: ObservableObject {
    // peek acil iş gelince adın kısa süre çentiğin altında görünmesidir.
    enum Stage { case resting, peek, open }

    @Published var stage = Stage.resting
    @Published var asks: [Ask] = []
    @Published var currentID: String?
    // wary geri alınamayan bir cevabın düğmesini kısa süre kapatır: Slack cevabı ya da soru başka türden bir kartın yerine gelince ve taslak ekrandayken
    // değişince. Yoksa öncekine nişanlanmış tık okunmamış olanı gönderirdi.
    @Published var wary = false
    @Published var busy = false
    @Published var note = ""
    @Published var failed = false
    // Box kartta yazılan yerdir: answer giden cevap, wish ajana düzeltme isteği.
    enum Box { case answer, wish }
    struct Slot: Hashable { let id: String; var box = Box.answer }
    struct Typed { var text: String; let draft: String }
    // writing klavyeyi alan kutudur; typed yazılan ve henüz gitmemiş metindir, Slack cevabı yalnız taslaktan farklıysa durur. draft yazılmaya başlanan taslaktır.
    @Published var writing: Box?
    @Published var typed: [Slot: Typed] = [:]
    @Published var notch = NSSize(width: 185, height: 32)

    var current: Ask? { asks.first { $0.id == currentID } }
    // calling başka bir karta bakılırken gelen acil iştir: çentiğin yanında ona geçen düğme çıkar. Acil bir karta bakılıyorsa yalnız durmuş ajan araya girer.
    var calling: Ask? { current?.kind.stops == true ? nil : asks.first { current?.urgent == true ? $0.kind.stops : $0.urgent == true } }
    // count tek listeli kart kalınca satırlarının sayısıdır, yoksa kaç iş olduğu.
    var count: Int { asks.count == 1 ? asks[0].rows?.count ?? 1 : asks.count }

    // wing çentiğin yanındaki payın genişliğidir: acil iş yokken menü çubuğundan az yer alır.
    var wing: CGFloat { asks.contains { $0.urgent == true } ? 46 : 34 }

    // File ajana gidecek yazıya eklenen dosyadır. path sunucunun kaydettiği yoldur, yükleme bitene dek boştur. failed olan
    // yüklenemedi: kullanıcı çıkarana dek kutu gönderilmez, yazı dosyasız gitmesin.
    struct File: Identifiable { let id: UUID; let name: String; let image: NSImage?; var path: String?; var failed = false }
    @Published var files: [Slot: [File]] = [:]
    func files(of ask: Ask, _ box: Box) -> [File] { files[Slot(id: ask.id, box: box)] ?? [] }

    // keep yalnız istenen işlerin yazılarını ve dosyalarını bırakır.
    func keep(_ wanted: (String) -> Bool) {
        typed = typed.filter { slot, _ in wanted(slot.id) }
        files = files.filter { slot, _ in wanted(slot.id) }
    }

    // draft kutunun yazılmadan önceki metnidir: cevapta Slack taslağı, ötekinde boş.
    func draft(of ask: Ask, _ box: Box = .answer) -> String { box == .answer ? ask.reply?.draft ?? "" : "" }
    // text kutuda duran metindir: yazılan, yoksa taslak.
    func text(of ask: Ask, _ box: Box = .answer) -> String { typed[Slot(id: ask.id, box: box)]?.text ?? draft(of: ask, box) }
    // outdated kutudaki metnin ajanın değiştirdiği eski taslağa dayandığını söyler.
    func outdated(_ ask: Ask) -> Bool { typed[Slot(id: ask.id)].map { $0.draft != draft(of: ask) } ?? false }
    // outgoing kutudan gidecek metindir, sonunda dosyaların yoluyla (web/src/attachments.tsx withFiles); boşsa ya da dosya hâlâ yükleniyorsa nil.
    func outgoing(_ box: Box = .answer) -> String? {
        guard let current else { return nil }
        let files = files(of: current, box), text = text(of: current, box).trimmingCharacters(in: .whitespacesAndNewlines)
        guard files.allSatisfy({ $0.path != nil }) else { return nil }
        let lines = (text.isEmpty ? [] : [text]) + files.compactMap { $0.path.map { "Ekli dosya: \($0)" } }
        return lines.isEmpty ? nil : lines.joined(separator: "\n")
    }
    // submits yazılanın ajana gittiğini, yani Enter'ın gönderdiğini söyler; Slack'e giden cevabı yalnız kartın kendi düğmesi gönderir.
    func submits(_ box: Box) -> Bool { box == .wish || current?.kind == .question }
    func submit(_ box: Box) {
        guard submits(box), let current, let text = outgoing(box) else { return }
        answer(box == .wish ? .revise(note: text, text: self.text(of: current)) : .option(text))
    }

    var answer: (Answer) -> Void = { _ in }
    // step oklarla önceki ya da sonraki karta, go verilen karta geçer.
    var step: (Int) -> Void = { _ in }
    var go: (Ask) -> Void = { _ in }
    // write klavyeyi cevap kutusuna alır ya da öndeki uygulamaya geri verir.
    var write: (Box?) -> Void = { _ in }
    var type: (String, Box) -> Void = { _, _ in }
    // sayInChat cümleyi kopyalar ve sohbeti (adresi varsa) açar. Cevap gitmez: izin, kullanıcı cümleyi sohbete kendisi gönderince geçerlidir, kart o zaman kapanır.
    var sayInChat: (String, String?) -> Void = { _, _ in }
    // attach yapıştırılan dosyaları kutuya ekler, detach birini çıkarır.
    var attach: ([Pasted], Box) -> Void = { _, _ in }
    var detach: (File, Box) -> Void = { _, _ in }
    var openPanel: () -> Void = {}
    var openURL: (String) -> Void = { _ in }
}

private let ink = Color.white, soft = Color.white.opacity(0.62), green = Color(red: 0.2, green: 0.78, blue: 0.35), red = Color(red: 1, green: 0.42, blue: 0.4), amber = Color(red: 1, green: 0.78, blue: 0.35), blue = Color(red: 0.45, green: 0.72, blue: 1)
private let codeFont = NSFont.monospacedSystemFont(ofSize: 13, weight: .regular), textFont = NSFont.systemFont(ofSize: 14)
private let islandWidth: CGFloat = 620, inset: CGFloat = 48, blockInset: CGFloat = 10, rowHeight: CGFloat = 96, answerLimit: CGFloat = 110, draftLimit: CGFloat = 200

private extension Ask.Kind {
    var icon: String {
        switch self {
        case .permission: return "hand.raised.fill"
        case .window, .question: return "questionmark.bubble.fill"
        case .reply: return "bubble.left.fill"
        case .followUps, .reminder: return "bell.fill"
        case .reviews: return "arrow.triangle.pull"
        }
    }
    var color: Color {
        switch self {
        case .permission: return red
        case .window, .question, .reply: return amber
        case .followUps, .reminder, .reviews: return blue
        }
    }
    // arrived başka karta bakılırken çıkan düğmenin yazısıdır.
    var arrived: String {
        switch self {
        case .permission: return "İzin geldi"
        case .window: return "Ajan bekliyor"
        case .question: return "Soru geldi"
        case .reply: return "Acil Slack"
        case .reminder, .followUps, .reviews: return "Yeni iş"
        }
    }
    // stops ajanın durup beklediğini söyler: yalnız o zaman simge yanıp söner.
    var stops: Bool { self == .permission || self == .window }
}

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
    var small = false
    @Environment(\.isEnabled) private var enabled
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.font(.system(size: small ? 13 : 15, weight: .semibold)).foregroundColor(text).lineLimit(1).padding(.horizontal, small ? 10 : 16).frame(maxWidth: small ? .infinity : nil).frame(height: small ? 30 : 36)
            .background(RoundedRectangle(cornerRadius: 10).fill(fill)).opacity(enabled ? configuration.isPressed ? 0.75 : 1 : 0.4).contentShape(Rectangle())
    }
}

// blockHeight metnin kutudaki yüksekliğidir.
private func blockHeight(_ text: String, _ font: NSFont) -> CGFloat {
    let size = NSSize(width: islandWidth - 2 * inset - 2 * blockInset, height: .greatestFiniteMagnitude)
    return ceil((text as NSString).boundingRect(with: size, options: [.usesLineFragmentOrigin, .usesFontLeading], attributes: [.font: font]).height) + 2 * blockInset
}

// writtenHeight yazılan metnin yüksekliğidir; sondaki boşluk yeni açılan satırı da saydırır. boxHeight kutunun yüksekliğidir.
private func writtenHeight(_ text: String) -> CGFloat { blockHeight(text + " ", textFont) }
private func boxHeight(_ text: String, _ ask: Ask, _ box: IslandModel.Box) -> CGFloat { min(writtenHeight(text), ask.reply != nil && box == .answer ? draftLimit : answerLimit) }

// TextBlock metni ölçülü bir kutuda gösterir; sığmazsa kaydırılır ve devamı olduğu yazar.
private struct TextBlock: View {
    let text: String
    var font = textFont
    let limit: CGFloat

    var body: some View {
        let height = blockHeight(text, font)
        VStack(alignment: .leading, spacing: 6) {
            ScrollView { Text(text).font(Font(font)).foregroundColor(ink).frame(maxWidth: .infinity, alignment: .leading).padding(blockInset) }
                .id(text).scrollIndicators(.visible).frame(height: min(height, limit)).background(RoundedRectangle(cornerRadius: 9).fill(Color.white.opacity(0.1)))
            if height > limit { Small(text: "Devamı var, aşağı kaydır.", color: amber) }
        }
    }
}

// AnswerView metnin yazıldığı alandır. Ajana giden yazıyı Enter gönderir, Shift+Enter satır açar; Slack cevabında Enter de satır açar, mesaj yalnız düğmeyle gider. Esc bırakır.
private final class AnswerView: NSTextView {
    var model: IslandModel?
    var box = IslandModel.Box.answer
    // Her kutunun geri alması kendinindir: ortak olsaydı not yazarken ⌘Z üstteki cevabı değiştirirdi.
    private let ownUndo = UndoManager()
    override var undoManager: UndoManager? { ownUndo }

    override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }

    override func mouseDown(with event: NSEvent) {
        guard isEditable else { return }
        model?.write(box)
        window?.makeFirstResponder(self)
        super.mouseDown(with: event)
    }

    override func keyDown(with event: NSEvent) {
        if event.keyCode == 36, event.modifierFlags.contains(.shift), !hasMarkedText() { return insertNewlineIgnoringFieldEditor(nil) }
        super.keyDown(with: event)
    }

    override func insertNewline(_ sender: Any?) {
        if model?.submits(box) == true { model?.submit(box) } else { insertNewlineIgnoringFieldEditor(sender) }
    }
    override func cancelOperation(_ sender: Any?) { model?.write(nil) }

    override func paste(_ sender: Any?) {
        guard let pasted = Pasted.read() else { return pasteAsPlainText(sender) }
        if isEditable { model?.attach(pasted, box) }
    }

    // Düz metin kutusu yalnız görsel taşıyan panoda Yapıştır'ı kapatırdı.
    override func validateUserInterfaceItem(_ item: NSValidatedUserInterfaceItem) -> Bool {
        item.action == #selector(paste(_:)) && isEditable && Pasted.board.availableType(from: [.fileURL, .png, .tiff]) != nil || super.validateUserInterfaceItem(item)
    }

    override func didChangeText() {
        super.didChangeText()
        model?.type(string, box)
    }
}

private struct AnswerField: NSViewRepresentable {
    @ObservedObject var model: IslandModel
    let text: String
    let box: IslandModel.Box

    func makeNSView(context: Context) -> NSScrollView {
        let view = AnswerView(frame: .zero)
        view.model = model
        view.box = box
        view.appearance = NSAppearance(named: .darkAqua)
        view.font = textFont
        view.textColor = .white
        view.insertionPointColor = .white
        view.drawsBackground = false
        view.isRichText = false
        view.allowsUndo = true
        view.isAutomaticQuoteSubstitutionEnabled = false
        view.isAutomaticDashSubstitutionEnabled = false
        view.textContainerInset = NSSize(width: blockInset, height: blockInset)
        view.textContainer?.lineFragmentPadding = 0
        view.isVerticallyResizable = true
        view.maxSize = NSSize(width: CGFloat.greatestFiniteMagnitude, height: .greatestFiniteMagnitude)
        view.autoresizingMask = .width
        view.setAccessibilityLabel(box == .wish ? "Ajana not" : "Gidecek cevap")
        let scroll = NSScrollView()
        scroll.drawsBackground = false
        scroll.hasVerticalScroller = true
        scroll.autohidesScrollers = true
        scroll.documentView = view
        return scroll
    }

    func updateNSView(_ scroll: NSScrollView, context: Context) {
        guard let view = scroll.documentView as? AnswerView else { return }
        if view.string != text {
            view.string = text
            view.scrollToBeginningOfDocument(nil)
            view.undoManager?.removeAllActions() // geri alma eski metnin yerlerini tutar
        }
        view.isEditable = !model.busy
    }
}

private struct Small: View {
    let text: String
    var color = soft
    var body: some View { Text(text).font(.system(size: 13)).foregroundColor(color).lineLimit(3).fixedSize(horizontal: false, vertical: true) }
}

private func copy(_ text: String) -> Bool {
    Pasted.board.clearContents()
    return Pasted.board.setString(text, forType: .string)
}

// CopyButton metni panoya alır ve aldığını kısa süre söyler.
private struct CopyButton: View {
    let text: String
    @State private var copied = false
    var body: some View {
        Button {
            copied = copy(text)
            DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) { copied = false }
        } label: {
            Label(copied ? "Kopyalandı" : "Kopyala", systemImage: copied ? "checkmark" : "doc.on.doc").font(.system(size: 13, weight: .medium)).foregroundColor(copied ? green : soft).frame(minHeight: 24).contentShape(Rectangle())
        }.buttonStyle(.plain)
    }
}

// AskCard işin kendisidir. Düğmeler hep en altta durur: sıradaki iş kısa da olsa imlecin altından kaçmazlar.
struct AskCard: View {
    @ObservedObject var model: IslandModel
    let ask: Ask

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Image(systemName: ask.kind.icon).font(.system(size: 14, weight: .bold)).foregroundColor(ask.kind.color)
                Text(ask.rows != nil ? ask.text : ask.who).font(.system(size: 16, weight: .bold)).foregroundColor(ink).lineLimit(1)
                if let item = ask.work_item { Text(item).font(.system(size: 12, weight: .semibold)).foregroundColor(soft).padding(.horizontal, 7).padding(.vertical, 2).background(Capsule().fill(Color.white.opacity(0.12))) }
                Spacer(minLength: 0)
                if model.asks.count > 1, let at = model.asks.firstIndex(where: { $0.id == ask.id }) { Text("\(at + 1) / \(model.asks.count)").font(.system(size: 13, weight: .medium).monospacedDigit()).foregroundColor(soft) }
            }
            content
            if !model.note.isEmpty { Small(text: model.note, color: model.failed ? red : amber) }
            Spacer(minLength: 0)
            HStack(spacing: 10) {
                actions
                Spacer(minLength: 0)
                link("Panelde aç", 14) { model.openPanel() }
            }
        }
        .padding(.horizontal, inset).padding(.top, 6).padding(.bottom, 16)
        .overlay(alignment: .leading) { arrow("chevron.left", "Önceki", -1) }
        .overlay(alignment: .trailing) { arrow("chevron.right", "Sonraki", 1) }
    }

    // arrow kartın kenarındaki oktur; düğmelerden uzakta, hep aynı yanda durur.
    @ViewBuilder private func arrow(_ icon: String, _ name: String, _ by: Int) -> some View {
        if model.asks.count > 1 {
            Button { model.step(by) } label: {
                Image(systemName: icon).font(.system(size: 16, weight: .bold)).foregroundColor(ink).frame(width: 30, height: 64).background(RoundedRectangle(cornerRadius: 9).fill(Color.white.opacity(0.12))).frame(width: inset, height: 110).contentShape(Rectangle())
            }.buttonStyle(.plain).disabled(model.busy).help(name).accessibilityLabel(name)
        }
    }

    @ViewBuilder private var content: some View {
        if let permission = ask.permission {
            line("\(permission.toolName) için \(permission.helper == true ? "alt ajan " : "")izin istiyor")
            if permission.stopped == true { Small(text: "Claude Code'un otomatik kontrolü bunu durdurdu. İzin verirsen çalışır.", color: amber) }
            if let note = permission.note, !note.isEmpty { Small(text: note) }
            TextBlock(text: permission.text, font: codeFont, limit: 230)
            if let hidden = permission.hidden, !hidden.isEmpty { Small(text: hidden, color: amber) }
            if let extra = permission.extra, !extra.isEmpty { Small(text: "Ayarlar: \(extra)") }
            if let dir = permission.dir, !dir.isEmpty { Small(text: "Klasör: \((dir as NSString).abbreviatingWithTildeInPath)") }
        } else if let reply = ask.reply {
            titled("Yazdığı\(reply.channel.map { " · \($0)" } ?? "")", copy: ask.text)
            TextBlock(text: ask.text, limit: 110)
            if let problem = reply.problem { Small(text: problem, color: amber) }
            if reply.known > 0 {
                Small(text: "Bu konuşmaya zaten yazıldı. Göndermeden önce oku.", color: red)
                TextBlock(text: reply.written, limit: 80)
            }
            if model.outdated(ask) {
                titled("Ajan taslağı değiştirdi, yenisi bu. Kutuda senin yazdığın duruyor.", amber, copy: reply.draft ?? "")
                TextBlock(text: reply.draft ?? "", limit: 80)
            }
            titled("Gidecek cevap\(reply.thread_ts?.isEmpty == false ? ", konuşmanın altına" : "")", copy: model.text(of: ask))
            if reply.editable {
                box(.answer, "Cevabı yaz")
                HStack {
                    if writtenHeight(model.text(of: ask)) > draftLimit { Small(text: "Devamı var, kaydır. Düzeltmek için metne tıkla.", color: amber) } else { Small(text: "Düzeltmek için metne tıkla. Yalnız yeşil düğme gönderir.") }
                    Spacer(minLength: 0)
                    if model.typed[.init(id: ask.id)] != nil { link("Taslağa dön", 13) { model.type(reply.draft ?? "", .answer) }.disabled(model.busy) }
                }.frame(height: 28)
            } else { TextBlock(text: reply.draft ?? "", limit: draftLimit) }
            if reply.revisable {
                box(.wish, "Ajana düzelttir: ne değişsin? Görsel yapıştırabilirsin.")
                submitRow(.wish, "Düzelttir", "Enter ajana yollar, yeni taslak gelir.")
            }
        } else if let rows = ask.rows {
            ScrollView {
                LazyVStack(spacing: 0) { ForEach(rows) { line in row(line) } }
            }.scrollIndicators(.visible).frame(height: min(CGFloat(rows.count) * rowHeight, 3.5 * rowHeight))
        } else {
            TextBlock(text: ask.text, limit: 200)
            if let detail = ask.detail {
                if let earlier = detail.earlier, !earlier.isEmpty { quoted("Giden mesaj", earlier) }
                if let now = detail.now, !now.isEmpty { quoted("Durdurulan mesaj", now) }
                if let say = detail.say { quoted("Sohbete göndereceğin cümle", say) }
            }
            if ask.writable {
                box(.answer, "Ya da kendi cevabını yaz, görsel yapıştırabilirsin")
                // Gönder seçeneklerin yerine geçmez: kutuya yanlışlıkla tıklayan seçeneğe yine basabilir.
                submitRow(.answer, "Gönder", "Enter gönderir, Shift+Enter yeni satır açar.")
            } else if ask.kind == .question { Small(text: "Bunun ayrıntısı var, panelde okuyup cevapla.", color: amber) }
        }
    }

    @ViewBuilder private var actions: some View {
        switch ask.kind {
        case .permission:
            main("İzin ver") { model.answer(.allow(true)) }
            other("Reddet", red) { model.answer(.allow(false)) }
        case .window:
            if let url = appURL { main("\(ask.place == "desktop" ? "Claude Desktop'ta" : "VS Code'da") cevapla") { model.openURL(url) } }
        case .question:
            let options = ask.choices ?? []
            // Kısa düğmeler yan yana, uzunlar alt alta durur.
            let layout = options.joined().count <= 34 ? AnyLayout(HStackLayout(spacing: 10)) : AnyLayout(VStackLayout(alignment: .leading, spacing: 8))
            layout {
                ForEach(Array(options.enumerated()), id: \.element) { index, option in
                    if index == 0 { main(option) { if let say = ask.detail?.say { model.sayInChat(say, appURL) } else { model.answer(.option(option)) } } } else { other(option) { model.answer(.option(option)) } }
                }
            }.disabled(model.wary || !model.files(of: ask, .answer).isEmpty) // seçenek dosyayı götürmez, sessizce düşmesin
        case .reply:
            if let reply = ask.reply, reply.editable {
                main(reply.approve) { if let text = model.outgoing() { model.answer(.send(text)) } }.disabled(model.wary || model.outgoing() == nil)
                other("Cevap verme", red) { model.answer(.reject) }
            } else { other("Göndermekten vazgeç", red) { model.answer(.reject) } }
        case .reminder:
            main("Tamam") { model.answer(.done) }
            other("1 saat ertele") { model.answer(.snooze) }
        case .reviews, .followUps:
            EmptyView()
        }
    }

    private var appURL: String? {
        guard let id = ask.session_id?.addingPercentEncoding(withAllowedCharacters: .alphanumerics) else { return nil }
        switch ask.place {
        case "vscode": return "vscode://anthropic.claude-code/open?session=\(id)"
        case "desktop": return "claude://resume?session=\(id)"
        default: return nil
        }
    }

    private func row(_ row: Ask.Row) -> some View {
        HStack(alignment: .top, spacing: 10) {
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(row.head).font(.system(size: 14, weight: .bold)).foregroundColor(ink)
                    Text(row.meta).font(.system(size: 12)).foregroundColor(soft)
                }.lineLimit(1)
                Text(row.title).font(.system(size: 13)).foregroundColor(ink).lineLimit(row.note.isEmpty ? 3 : 2)
                if !row.note.isEmpty { Text(row.note).font(.system(size: 12)).foregroundColor(row.warn ? amber : soft).lineLimit(2) }
            }.frame(maxWidth: .infinity, alignment: .leading)
            VStack(spacing: 6) {
                other("Aç", blue, small: true) { model.openURL(row.link) }
                other(ask.kind == .reviews ? "Baktım" : "Kapat", small: true) { model.answer(.close(row)) }
            }.frame(width: 84)
        }
        .padding(.vertical, 8).frame(height: rowHeight, alignment: .top)
        .overlay(alignment: .bottom) { Rectangle().fill(Color.white.opacity(0.12)).frame(height: 1) }
        .help("\(row.title)\n\(row.note)")
    }

    // box metnin yazıldığı kutudur.
    private func box(_ box: IslandModel.Box, _ hint: String) -> some View {
        let text = model.text(of: ask, box), on = model.writing == box
        return AnswerField(model: model, text: text, box: box).id(ask.id).frame(height: boxHeight(text, ask, box))
            .overlay(alignment: .topLeading) { if text.isEmpty { Text(hint).font(Font(textFont)).foregroundColor(soft).padding(blockInset).allowsHitTesting(false) } }
            .background(RoundedRectangle(cornerRadius: 9).strokeBorder(on ? green : Color.white.opacity(0.3), lineWidth: on ? 2 : 1))
    }

    // submitRow ajana giden kutunun altındaki düğmedir.
    @ViewBuilder private func submitRow(_ box: IslandModel.Box, _ title: String, _ hint: String) -> some View {
        let files = model.files(of: ask, box)
        if !files.isEmpty {
            ScrollView(.horizontal) { HStack(spacing: 8) { ForEach(files) { file in chip(file, box) } } }.frame(height: 44)
        }
        HStack {
            if files.contains(where: \.failed) { Small(text: "Yüklenemeyen dosyayı çıkarıp yeniden dene.", color: red) } else { Small(text: files.contains { $0.path == nil } ? "Dosya yükleniyor…" : files.isEmpty ? hint : "Dosya yalnız \(title) ile gider.") }
            Spacer(minLength: 0)
            other(title, green, small: true) { model.submit(box) }.disabled(model.wary || model.outgoing(box) == nil).frame(width: 90)
        }
    }

    private func chip(_ file: IslandModel.File, _ box: IslandModel.Box) -> some View {
        HStack(spacing: 6) {
            if let image = file.image { Image(nsImage: image).resizable().scaledToFill().frame(width: 36, height: 36).clipShape(RoundedRectangle(cornerRadius: 6)) } else { Image(systemName: "doc").foregroundColor(soft).frame(width: 24) }
            Text(file.name).font(.system(size: 13)).foregroundColor(ink).lineLimit(1).truncationMode(.middle).frame(maxWidth: 160)
            Button { model.detach(file, box) } label: { Image(systemName: "xmark").font(.system(size: 11, weight: .bold)).foregroundColor(soft).frame(width: 28, height: 36).contentShape(Rectangle()) }
                .buttonStyle(.plain).disabled(model.busy).help("Çıkar").accessibilityLabel("\(file.name) dosyasını çıkar")
        }.padding(.leading, 4).frame(height: 44).background(RoundedRectangle(cornerRadius: 9).fill(Color.white.opacity(0.1))).overlay { if file.failed { RoundedRectangle(cornerRadius: 9).strokeBorder(red) } }.opacity(file.path == nil && !file.failed ? 0.55 : 1)
    }

    @ViewBuilder private func quoted(_ title: String, _ text: String) -> some View {
        titled(title, copy: text)
        TextBlock(text: text, limit: 80)
    }

    private func titled(_ title: String, _ color: Color = soft, copy text: String) -> some View {
        HStack {
            Small(text: title, color: color)
            Spacer(minLength: 0)
            CopyButton(text: text)
        }
    }

    private func line(_ text: String) -> some View { Text(text).font(.system(size: 14, weight: .medium)).foregroundColor(ink) }
    private func main(_ title: String, _ run: @escaping () -> Void) -> some View { Button(title, action: run).buttonStyle(IslandButton(fill: green, text: .black)).disabled(model.busy) }
    private func other(_ title: String, _ color: Color = ink, small: Bool = false, _ run: @escaping () -> Void) -> some View { Button(title, action: run).buttonStyle(IslandButton(fill: Color.white.opacity(0.14), text: color, small: small)).disabled(model.busy) }
    private func link(_ title: String, _ size: CGFloat, _ run: @escaping () -> Void) -> some View { Button(action: run) { Text(title).font(.system(size: size, weight: .medium)).foregroundColor(soft).frame(minHeight: 28).contentShape(Rectangle()) }.buttonStyle(.plain) }
}

// Sign çentiğin yanındaki işarettir. Yanıp sönme yalnız durmuş ajan beklerken çalışır.
private struct Sign: View {
    let kind: Ask.Kind
    @State private var dim = false
    var body: some View {
        Image(systemName: kind.icon).font(.system(size: 14, weight: .bold)).foregroundColor(kind.color).opacity(dim ? 0.35 : 1).onAppear {
            guard kind.stops, !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion else { return }
            withAnimation(.easeInOut(duration: 0.7).repeatForever(autoreverses: true)) { dim = true }
        }
    }
}

struct IslandView: View {
    @ObservedObject var model: IslandModel

    var body: some View {
        VStack(spacing: 0) {
            // Çentiğin iki yanı: solda en öndeki işin işareti, sağda kaç iş olduğu.
            HStack(spacing: 0) {
                ZStack { if let kind = model.asks.first?.kind { Sign(kind: kind).id(kind) } }.frame(width: model.wing)
                Spacer(minLength: 0)
                if model.stage == .open, let ask = model.calling {
                    Button { model.go(ask) } label: {
                        Text("\(ask.kind.arrived) ›").font(.system(size: 13, weight: .bold)).foregroundColor(.black).padding(.horizontal, 10).frame(height: 22).background(Capsule().fill(ask.kind.color)).contentShape(Rectangle())
                    }.buttonStyle(.plain).disabled(model.busy).help(ask.headline)
                }
                Text("\(model.count)").font(.system(size: 14, weight: .bold).monospacedDigit()).foregroundColor(ink).frame(width: model.wing)
            }.frame(height: model.notch.height)
            if let ask = model.current {
                if model.stage == .open { AskCard(model: model, ask: ask).transition(.opacity) }
                if model.stage == .peek { Text(ask.headline).font(.system(size: 14, weight: .semibold)).foregroundColor(ink).lineLimit(1).padding(.horizontal, 16).frame(height: 32).transition(.opacity) }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        .background(Color.black).clipShape(IslandShape(radius: model.stage == .open ? 22 : 12))
        .accessibilityElement(children: .contain).accessibilityLabel("Senden beklenenler")
    }
}

// IslandPanel menü çubuğunun üstünde kalır ve yalnız cevap yazılırken anahtar pencere olur.
private final class IslandPanel: NSPanel {
    weak var model: IslandModel?
    override var canBecomeKey: Bool { model?.writing != nil }
    override var canBecomeMain: Bool { false }
    override func constrainFrameRect(_ frame: NSRect, to screen: NSScreen?) -> NSRect { frame }
}

private final class IslandHost: NSHostingView<IslandView> {
    override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true } // pencere öne geçmeden ilk tık düğmeye gider
}

struct UploadError: Error { let text: String }

final class Island {
    // settle yeni görünen işin tık almadığı süredir: çift tık sonrakini cevaplamasın. İnsan bu sürede okuyup basamaz, bekleme hissedilmez.
    static let settle = 0.4, warySettle = 1.2, peekTime = 5.0
    let model = IslandModel()
    private(set) var panel: NSPanel
    // takesKeyboard deneme programında kapalıdır: kullanıcının yazdığı yer değişmesin.
    var takesKeyboard = true
    // pointer imlecin yeridir; deneme programı kendi yerini verir.
    var pointer: () -> NSPoint = { NSEvent.mouseLocation }
    private var hovering = false
    private var lookTimer: Timer?, hoverTimer: Timer?, peekTimer: Timer?, waryTimer: Timer?
    // readDrafts Slack kartlarında kullanıcıya en son gösterilen hâldir: taslak ve konuşmaya o ana dek yazılanlar.
    private var readDrafts: [String: String] = [:]
    // lastKind ada açıldığından beri en son gösterilen kartın türüdür.
    private var shownAt = 0.0, lastKind: Ask.Kind?
    // held cevap yoldayken gelen listedir: o sırada ada değişmez, tanıtma sorusunun kodu ekranda kalsın.
    private var held: [Ask]?
    // tall ada açıkken ulaştığı yüksekliktir: sıradaki istek kısaysa ada küçülüp imlecin altından çekilmesin.
    private var tall: CGFloat = 0

    private static func makePanel(_ model: IslandModel) -> NSPanel {
        let panel = IslandPanel(contentRect: .zero, styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: false)
        panel.model = model
        let host = IslandHost(rootView: IslandView(model: model))
        host.sizingOptions = []
        panel.contentView = host
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = false
        panel.level = NSWindow.Level(rawValue: NSWindow.Level.mainMenu.rawValue + 3)
        panel.collectionBehavior = [.canJoinAllSpaces, .stationary, .fullScreenAuxiliary, .ignoresCycle]
        panel.hidesOnDeactivate = false
        panel.isReleasedWhenClosed = false
        panel.animationBehavior = .none
        return panel
    }

    // send cevabı gönderir; hata metni ya da nil ile döner.
    // upload dosyayı kaydeder; yolu ya da hata metniyle döner.
    init(send: @escaping (Ask, Answer, @escaping (String?) -> Void) -> Void, upload: @escaping (Pasted, @escaping (Result<String, UploadError>) -> Void) -> Void, openPanel: @escaping (String) -> Void, openURL: @escaping (String) -> Void) {
        panel = Self.makePanel(model)
        model.answer = { [weak self] answer in
            guard let self, let ask = self.model.current, !self.model.busy, self.settled else { return }
            self.model.busy = true
            self.say("")
            send(ask, answer) { [weak self] error in
                guard let self else { return }
                if error == nil {
                    self.write(nil)
                    self.model.keep { $0 != ask.id }
                }
                self.finish { error == nil ? answer.applied(to: $0, id: ask.id) : $0 }
                if let error, self.model.currentID == ask.id { self.say(error, failed: true) }
                if !self.hovering { self.hover(false) }
            }
        }
        model.step = { [weak self] by in
            guard let self, let at = self.model.asks.firstIndex(where: { $0.id == self.model.currentID }) else { return }
            self.model.go(self.model.asks[(at + by + self.model.asks.count) % self.model.asks.count])
        }
        // Kullanıcının kendi geçtiği kartta düğmeler beklemez.
        model.go = { [weak self] ask in
            self?.lastKind = nil
            self?.show(ask)
        }
        model.write = { [weak self] in self?.write($0) }
        model.type = { [weak self] text, box in
            guard let self, let ask = self.model.current else { return }
            let slot = IslandModel.Slot(id: ask.id, box: box), before = self.model.text(of: ask, box), draft = self.model.draft(of: ask, box)
            self.model.typed[slot] = text == draft ? nil : .init(text: text, draft: self.model.typed[slot]?.draft ?? draft)
            if boxHeight(before, ask, box) != boxHeight(text, ask, box) { self.place(animated: true) }
        }
        model.attach = { [weak self] pasted, box in
            guard let self, let ask = self.model.current else { return }
            guard self.model.submits(box) else { return self.say("Slack cevabına dosya eklenemez, yalnız ajana giden nota eklenir.", failed: true) }
            let slot = IslandModel.Slot(id: ask.id, box: box), taken = pasted.filter { !$0.data.isEmpty && $0.data.count <= Pasted.limit }.prefix(Pasted.most - self.model.files(of: ask, box).count)
            for one in taken {
                let file = IslandModel.File(id: UUID(), name: one.name, image: one.thumbnail)
                self.model.files[slot, default: []].append(file)
                upload(one) { [weak self] result in
                    guard let self, let at = self.model.files[slot]?.firstIndex(where: { $0.id == file.id }) else { return }
                    switch result {
                    case .success(let path): self.model.files[slot]?[at].path = path
                    case .failure(let error):
                        self.model.files[slot]?[at].failed = true
                        if self.model.currentID == slot.id { self.say("\(one.name) eklenemedi: \(error.text)", failed: true) }
                    }
                }
            }
            self.say(taken.count < pasted.count ? "Bazıları eklenmedi: en çok \(Pasted.most) dosya, her biri en çok 25 MB. Klasör ve boş dosya eklenmez." : "", failed: true)
        }
        model.detach = { [weak self] file, box in
            guard let self, let id = self.model.currentID else { return }
            self.model.files[.init(id: id, box: box)]?.removeAll { $0.id == file.id }
        }
        model.sayInChat = { [weak self] text, url in
            guard let self, self.settled else { return }
            guard copy(text) else { return self.say("Kopyalanamadı, Panelde aç.", failed: true) }
            if let url { openURL(url) }
            self.say("Kopyalandı. \(url == nil ? "Sohbetin penceresinde" : "Açılan sohbette") ⌘V yap, Enter'a bas. İzin o zaman geçerli olur.")
        }
        // Kullanıcı başka yere tıkladı: yazdığı durur, ada normal hâline döner.
        NotificationCenter.default.addObserver(forName: NSWindow.didResignKeyNotification, object: nil, queue: .main) { [weak self] note in
            if let self, note.object as? NSPanel === self.panel { self.write(nil) }
        }
        model.openPanel = { [weak self] in
            guard let path = self?.model.current?.panel else { return }
            self?.close()
            openPanel(path)
        }
        model.openURL = openURL
        NotificationCenter.default.addObserver(forName: NSApplication.didChangeScreenParametersNotification, object: nil, queue: .main) { [weak self] _ in self?.place(animated: false) }
        NSWorkspace.shared.notificationCenter.addObserver(forName: NSWorkspace.activeSpaceDidChangeNotification, object: nil, queue: .main) { [weak self] _ in
            self?.follow(after: [0, 0.5]) // ikincisi geçiş animasyonu bitince
        }
    }

    private func follow(after delays: [Double]) {
        for delay in delays { DispatchQueue.main.asyncAfter(deadline: .now() + delay) { [weak self] in self?.follow() } }
    }

    // follow bekleyen iş varken bulunulan masaüstünde görünmeyen adayı oraya getirir. macOS uzun yaşayan paneli bütün masaüstlerinde durması istendiği hâlde bir tam
    // ekran uygulamanın masaüstüne bağlı bırakabiliyor (26.7'de ölçüldü); yeni kurulan panel hepsinde görünür.
    private func follow() {
        guard !model.asks.isEmpty, !onScreen else { return }
        write(nil)
        let old = panel
        panel = Self.makePanel(model)
        panel.setFrame(old.frame, display: true)
        old.contentView = nil
        old.close()
        panel.orderFrontRegardless()
        place(animated: false)
    }

    // onScreen pencere sunucusunun söylediğidir: panel.isVisible başka masaüstünde kalan panel için de doğrudur.
    private var onScreen: Bool {
        let info = CGWindowListCopyWindowInfo(.optionIncludingWindow, CGWindowID(panel.windowNumber)) as? [[String: Any]]
        return info?.first?[kCGWindowIsOnscreen as String] as? Bool ?? false
    }

    private var settled: Bool { ProcessInfo.processInfo.systemUptime - shownAt > Self.settle }

    // say adanın içinde bir satır gösterir: hata ya da Mac'teki tanıtma sorusunun kodu.
    func say(_ text: String, failed: Bool = false) {
        model.note = text
        model.failed = failed
        place(animated: true)
    }

    // write klavyeyi alır ya da bırakır. Bırakırken panel bir an sıradan çıkar: macOS klavyeyi öndeki uygulamaya ancak öyle geri verir.
    private func write(_ box: IslandModel.Box?) {
        guard box != model.writing else { return }
        model.writing = box
        if box != nil {
            if takesKeyboard { panel.makeKey() }
            return
        }
        panel.makeFirstResponder(nil)
        if panel.isKeyWindow {
            panel.orderOut(nil)
            panel.orderFrontRegardless()
        }
        guard !model.busy else { return }
        if let latest = held { update(latest) }
        if !hovering { hover(false) }
    }

    // release yanıtı gelmeyecek cevabı bırakır: panel yeniden yüklendi.
    func release() { if model.busy { finish() } }

    // finish yoldaki cevabı kapatır ve o sırada gelen listeyi uygular.
    private func finish(_ change: ([Ask]) -> [Ask] = { $0 }) {
        model.busy = false
        let latest = held ?? model.asks
        held = nil
        update(change(latest))
    }

    // update bekleyen istekleri yeniler. Açık istek cevaplanana kadar yerinde kalır; yeni gelen istek kendini kısa süre gösterir.
    func update(_ asks: [Ask]) {
        if model.busy {
            held = asks
            return
        }
        // Yazılan iş listeden düştüyse kart, yazma bitene kadar kalır: yoksa kalan tuşlar öndeki uygulamaya giderdi.
        let known = asks.isEmpty ? nil : Set(asks.map(\.id))
        var asks = asks
        if model.writing != nil, let current = model.current, !asks.contains(where: { $0.id == current.id && $0.writable }) {
            held = asks
            asks.removeAll { $0.id == current.id }
            asks.append(current)
            say(current.kind == .question ? "Bu soru listeden düştü, cevabın gitmeyebilir." : "Bu kart bu arada değişti, cevabın gitmeyebilir. Panelde bak.")
        } else if held != nil {
            held = nil
            say("")
        }
        let shown = Set(model.asks.map(\.id)), fresh = asks.first { $0.urgent == true && !shown.contains($0.id) }
        guard asks != model.asks else { return }
        let before = model.current
        model.asks = asks
        // Sunucu kapanınca liste boş gelir: yazılan ve okunan taslak durur.
        if let known {
            let kept = model.writing != nil ? known.union([model.currentID ?? ""]) : known
            readDrafts = readDrafts.filter { id, _ in kept.contains(id) }
            model.keep { kept.contains($0) }
        }
        guard let first = asks.first else {
            lookTimer?.invalidate()
            lookTimer = nil
            hovering = false
            hoverTimer?.invalidate()
            close()
            panel.orderOut(nil)
            return
        }
        // Ada kapalıyken hep en öndeki iş hazır durur; açıkken okunan iş cevaplanana kadar yerinde kalır.
        if model.current == nil || model.stage == .resting { show(first) }
        // Okunan kart yerinde değiştiyse (yeni taslak, düşen ya da yer değiştiren MR) tık yeniden bekler.
        if let before, let now = model.current, now.id == before.id, now != before {
            settle()
            place(animated: true)
        }
        if let fresh, model.stage != .open {
            show(fresh)
            peek()
        }
        place(animated: true)
        panel.orderFrontRegardless()
        follow(after: [0.3])
        if lookTimer == nil {
            lookTimer = Timer.scheduledTimer(withTimeInterval: 0.12, repeats: true) { [weak self] _ in self?.look() }
            lookTimer?.tolerance = 0.05 // MR'lar saatlerce bekler: sistem uyanmaları birleştirsin
        }
    }

    // look imlecin adanın üstünde olup olmadığına bakar; yalnız ada görünürken çalışır. Öndeki uygulama başkasıyken pencereye imleç olayı geleceği kesin değildir.
    private func look() {
        let inside = panel.frame.insetBy(dx: 0, dy: -1).contains(pointer()) // ekranın en üst satırı da sayılır
        if inside != hovering { hover(inside) }
    }

    private func show(_ ask: Ask) {
        guard model.currentID != ask.id else { return }
        write(nil)
        guard model.asks.contains(where: { $0.id == ask.id }) else { return } // yazma biterken liste yenilenmiş olabilir
        model.currentID = ask.id
        model.note = ""
        settle()
        place(animated: true)
    }

    private func settle() {
        shownAt = ProcessInfo.processInfo.systemUptime
        waryTimer?.invalidate()
        guard model.stage == .open, let ask = model.current else { return model.wary = false }
        // Okunduktan sonra değişen taslak uyarır: kart ekrandayken de, okla başka karta gidip dönünce de.
        let changed = ask.reply.map { reply in
            let now = "\((reply.recent ?? []).map(\.id)) \(reply.status) \(reply.draft ?? "")"
            return readDrafts.updateValue(now, forKey: ask.id).map { $0 != now } ?? false
        } ?? false
        if changed { (model.note, model.failed) = ("Kart değişti, yeniden oku.", false) }
        model.wary = changed || ((ask.kind == .reply || ask.kind == .question) && lastKind != nil && lastKind != ask.kind)
        lastKind = ask.kind
        guard model.wary else { return }
        waryTimer = Timer.scheduledTimer(withTimeInterval: Self.warySettle, repeats: false) { [weak self] _ in self?.model.wary = false }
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
            if inside { self.open() } else if !self.model.busy && self.model.writing == nil { self.close() }
        }
    }

    func open() {
        guard model.current != nil, model.stage != .open else { return }
        model.stage = .open
        lastKind = nil
        settle()
        place(animated: true)
    }

    func close() {
        tall = 0
        guard model.stage != .resting else { return }
        write(nil)
        model.stage = .resting
        if let first = model.asks.first { model.currentID = first.id }
        model.note = ""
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
        var size = NSSize(width: model.notch.width + 2 * model.wing, height: model.notch.height)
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
