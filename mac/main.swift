// AgentShell'in Mac uygulaması: paneli kendi penceresinde açar ve bildirimleri kendi adıyla gösterir. Açılırken sunucu yoksa onu başlatır, hiç durdurmaz.
import AppKit
import ServiceManagement
import UserNotifications
import WebKit

let baseURL = URL(string: ProcessInfo.processInfo.environment["AGENTSHELL_URL"] ?? "http://127.0.0.1:4242")!

// address panelin bir yolunun tam adresidir. Göreli URL verilirse WKWebView yalnız kök adresi açar.
func address(_ path: String) -> URL { URL(string: path, relativeTo: baseURL)?.absoluteURL ?? baseURL }

struct Notice: Decodable {
    let title: String
    let text: String
    let url: String
}

// panelRequest panelin kendi isteğidir: Origin olmadan sunucu izin metnini ve bildirimi vermez.
func panelRequest(_ path: String) -> URLRequest {
    var request = URLRequest(url: address(path))
    var origin = URLComponents(url: baseURL, resolvingAgainstBaseURL: false)!
    origin.path = ""
    request.setValue(origin.string, forHTTPHeaderField: "Origin")
    return request
}

// EventStream sunucunun olay akışını dinler; bağlantı koparsa üç saniyede bir yeniden dener.
final class EventStream: NSObject, URLSessionDataDelegate {
    private let query: String
    private let onEvent: (String, Data) -> Void
    // onLink bağlantı kurulunca true, kopunca false alır.
    private let onLink: (Bool) -> Void
    private var buffer = Data()
    private var event = ""
    private lazy var session: URLSession = {
        let config = URLSessionConfiguration.ephemeral
        config.timeoutIntervalForRequest = 60 // sunucu 20 saniyede bir yaşam satırı yollar
        config.timeoutIntervalForResource = .infinity
        return URLSession(configuration: config, delegate: self, delegateQueue: .main)
    }()

    init(query: String, onLink: @escaping (Bool) -> Void = { _ in }, onEvent: @escaping (String, Data) -> Void) {
        self.query = query
        self.onLink = onLink
        self.onEvent = onEvent
    }

    func connect() {
        buffer.removeAll()
        event = ""
        session.dataTask(with: panelRequest("/api/events?\(query)")).resume()
    }

    func urlSession(_ session: URLSession, dataTask: URLSessionDataTask, didReceive response: URLResponse, completionHandler: @escaping (URLSession.ResponseDisposition) -> Void) {
        completionHandler(.allow)
        onLink(true)
    }

    func urlSession(_ session: URLSession, dataTask: URLSessionDataTask, didReceive data: Data) {
        buffer.append(data)
        while let end = buffer.firstIndex(of: 0x0A) {
            let line = String(decoding: buffer[buffer.startIndex..<end], as: UTF8.self)
            buffer.removeSubrange(buffer.startIndex...end)
            if line.isEmpty {
                event = ""
            } else if line.hasPrefix("event: ") {
                event = String(line.dropFirst(7))
            } else if line.hasPrefix("data: ") {
                onEvent(event, Data(line.dropFirst(6).utf8))
            }
        }
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, didCompleteWithError error: Error?) {
        onLink(false)
        DispatchQueue.main.asyncAfter(deadline: .now() + 3) { self.connect() }
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate, UNUserNotificationCenterDelegate, WKNavigationDelegate, WKUIDelegate, WKDownloadDelegate, WKScriptMessageHandler, NSMenuItemValidation {
    private var window: NSWindow!
    private var web: WKWebView!
    private var stream: EventStream!
    private var island: Island!
    private var askStream: EventStream!
    private var askTimer: Timer?
    // askRead son okumanın sırasıdır: geç gelen eski yanıt cevaplanmış isteği geri getirmesin.
    private var askRead = 0
    private var linked = false
    // pending sunucu kapalıyken ya da panel yüklenmeden tıklanan bildirimin adresidir.
    private var pending: String?
    private var loaded = false
    private var listening = false
    private let guide = Guide()
    // guiding izin için yol gösterildiğini, asked macOS sorusunun bu açılışta sorulduğunu söyler.
    private var guiding = false
    private var asked = false
    private var permissionTimer: Timer?

    func applicationDidFinishLaunching(_ notification: Notification) {
        buildMenu()
        let config = WKWebViewConfiguration()
        config.applicationNameForUserAgent = "AgentShellMac"
        config.userContentController.add(self, name: "island")
        web = WKWebView(frame: .zero, configuration: config)
        web.navigationDelegate = self
        web.uiDelegate = self
        web.allowsBackForwardNavigationGestures = true
        web.isInspectable = true
        window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 1440, height: 920), styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false)
        window.title = "AgentShell"
        window.minSize = NSSize(width: 480, height: 400)
        window.isReleasedWhenClosed = false
        window.contentView = web
        window.center()
        window.setFrameAutosaveName("AgentShell")
        // Mac açılırken kendiliğinden başladıysa pencere öne gelmez, ada yeter.
        let event = NSAppleEventManager.shared().currentAppleEvent
        let atLogin = event?.eventID == kAEOpenApplication && event?.paramDescriptor(forKeyword: keyAEPropData)?.enumCodeValue == keyAELaunchedAsLogInItem
        if !atLogin { showWindow() }
        startAtLogin()
        startServerIfDown()
        loadPanel()

        let center = UNUserNotificationCenter.current()
        center.delegate = self
        // types=none: yalnız bildirimler gelir, panelin diğer olayları gelmez.
        stream = EventStream(query: "notify=app&types=none") { [weak self] event, data in
            if event == "notice", let notice = try? JSONDecoder().decode(Notice.self, from: data) { self?.show(notice) }
        }
        listenIfAllowed()
        startIsland()
    }

    // MARK: Çentikteki ada

    private func startIsland() {
        island = Island(send: { [weak self] ask, answer, done in self?.answer(ask, answer, done) }, upload: { [weak self] file, done in self?.upload(file, done) }, openPanel: { [weak self] path in
            self?.showWindow()
            self?.open(path: path)
        }, openURL: { [weak self] text in
            if text.hasPrefix("/") {
                self?.showWindow()
                self?.open(path: text)
                return
            }
            // Adres MR takibinden gelir: yalnız tarayıcı ve sohbet uygulamaları açılır.
            if let url = URL(string: text), ["http", "https", "vscode", "claude"].contains(url.scheme ?? "") { NSWorkspace.shared.open(url) }
        })
        // Sunucu kapanınca bekleyen istekler de düşer: ada boşalır.
        askStream = EventStream(query: "types=lounge", onLink: { [weak self] in
            self?.linked = $0
            if $0 { self?.readAsks() } else { self?.askRead += 1; self?.island.update([]) }
        }) { [weak self] _, _ in
            self?.askTimer?.invalidate()
            self?.askTimer = Timer.scheduledTimer(withTimeInterval: 0.2, repeats: false) { _ in self?.readAsks() }
        }
        askStream.connect()
        // Bazı işler yalnız zaman geçince kullanıcıya düşer (alınmayan ya da takılan gönderim); onlar için olay gelmez.
        Timer.scheduledTimer(withTimeInterval: 60, repeats: true) { [weak self] _ in if self?.linked == true { self?.readAsks() } }.tolerance = 10
    }

    private func readAsks() {
        askRead += 1
        let read = askRead
        URLSession.shared.dataTask(with: panelRequest("/api/lounge?only=waiting")) { data, _, _ in
            guard let data, let waiting = asks(from: data) else { return }
            DispatchQueue.main.async { if read == self.askRead { self.island.update(waiting) } }
        }.resume()
    }

    private func answer(_ ask: Ask, _ answer: Answer, _ done: @escaping (String?) -> Void) {
        let ref = ask.ref ?? ""
        switch answer {
        case .allow(let allow): decide(ref, allow, done)
        case .option(let text): post("/api/lounge/questions/\(ref)/answer", ["text": text], done)
        case .send(let text): post("/api/lounge/replies/\(ref)/decide", ["action": "approve", "seen": ask.reply?.updated_at ?? "", "text": text, "known": ask.reply?.known ?? 0], done)
        case .reject: post("/api/lounge/replies/\(ref)/decide", ["action": "reject", "seen": ask.reply?.updated_at ?? ""], done)
        case .revise(let note, let text): post("/api/lounge/replies/\(ref)/decide", ["action": "revise", "seen": ask.reply?.updated_at ?? "", "note": note, "text": text], done)
        case .done: post("/api/reminders/\(ref)/done", [:], done)
        case .snooze: post("/api/reminders/\(ref)/snooze", ["at": ISO8601DateFormatter().string(from: Date().addingTimeInterval(3600))], done)
        case .close(let row): post(row.path, row.body, done)
        }
    }

    // post panelin kendi isteğini gönderir; hata metni ya da nil ile döner.
    private func post(_ path: String, _ body: [String: Any], _ done: @escaping (String?) -> Void) {
        send(path, "application/json", (try? JSONSerialization.data(withJSONObject: body)) ?? Data()) { done($1) }
    }

    // upload görseli panelin yüklediği yere kaydeder.
    private func upload(_ file: Pasted, _ done: @escaping (Result<String, UploadError>) -> Void) {
        var name = URLComponents()
        name.queryItems = [URLQueryItem(name: "name", value: file.name)]
        send("/api/files?\(name.percentEncodedQuery ?? "")", "application/octet-stream", file.data) { fields, error in
            if error == nil, let path = fields["path"] { done(.success(path)) } else { done(.failure(UploadError(text: error ?? "yüklenemedi"))) }
        }
    }

    // send yanıtın alanlarını ve varsa hata metnini verir.
    private func send(_ path: String, _ type: String, _ body: Data, _ done: @escaping ([String: String], String?) -> Void) {
        var request = panelRequest(path)
        request.httpMethod = "POST"
        request.setValue(type, forHTTPHeaderField: "Content-Type")
        request.httpBody = body
        URLSession.shared.dataTask(with: request) { data, response, error in
            let fields = data.flatMap { try? JSONDecoder().decode([String: String].self, from: $0) } ?? [:]
            var text = error?.localizedDescription
            if let status = (response as? HTTPURLResponse)?.statusCode, status >= 300 { text = fields["error"] ?? "Kaydedilemedi (\(status))" }
            DispatchQueue.main.async { done(fields, text) }
        }.resume()
    }

    // decide izni panele imzalatır: izni yalnız tanınan bir anahtar verebilir ve o anahtar panelin deposundadır.
    private func decide(_ id: String, _ allow: Bool, _ done: @escaping (String?) -> Void) {
        guard loaded else { return done("Panel henüz yüklenmedi, birazdan yeniden dene.") }
        web.callAsyncJavaScript("if (!window.agentshellDecide) return 'Panel eski sürümde. Panelde aç, sonra ⌘R ile yenile.'; try { await window.agentshellDecide(id, allow); return '' } catch (error) { return error?.message || 'Cevap gönderilemedi' }", arguments: ["id": id, "allow": allow], in: nil, in: .page) { result in
            switch result {
            case .success(let text): done((text as? String).flatMap { $0.isEmpty ? nil : $0 })
            case .failure(let error): done(error.localizedDescription)
            }
        }
    }

    // Panel ilk izinde Mac'teki tanıtma sorusunun kodunu yollar.
    func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage) {
        guard let code = message.body as? String, code.count == 6, code.allSatisfy(\.isHexDigit) else { return }
        island.say("Mac'inde bir pencere açıldı. Orada \(code) yazıyorsa Evet'e bas; bu yalnız bir kez sorulur.")
    }

    // İzin Sistem Ayarları'ndan sonradan verilmiş olabilir: uygulamaya her dönüşte yeniden bakılır.
    func applicationDidBecomeActive(_ notification: Notification) { listenIfAllowed() }

    // İzin yoksa akışa bağlanılmaz: yoksa sunucu bildirimi buraya verir ve kimse görmez.
    private func listenIfAllowed() {
        UNUserNotificationCenter.current().getNotificationSettings { settings in
            DispatchQueue.main.async { self.allowed(settings.authorizationStatus) }
        }
    }

    private func allowed(_ status: UNAuthorizationStatus) {
        switch status {
        case .authorized, .provisional:
            permissionTimer?.invalidate()
            permissionTimer = nil
            if guiding {
                guiding = false
                guide.hide()
                show(Notice(title: "Bildirimler açık", text: "Slack cevapları ve ajan soruları buradan gelecek.", url: "/lounge"))
            }
            guard let stream, !listening else { return }
            listening = true
            stream.connect()
        case .notDetermined: askPermission()
        case .denied: explainDenied()
        default: break
        }
    }

    // startAtLogin ilk açılışta uygulamayı oturum açma öğelerine ekler; kullanıcı menüden kapatırsa bir daha eklemez.
    private func startAtLogin() {
        guard !UserDefaults.standard.bool(forKey: "loginItemSet") else { return }
        if (try? SMAppService.mainApp.register()) != nil { UserDefaults.standard.set(true, forKey: "loginItemSet") }
    }

    // startServerIfDown sunucu yanıt vermiyorsa onu bir kez, uygulama açılırken başlatır. Sonradan durursa dokunmaz: kullanıcı durdurmuş ya da güncelliyor olabilir.
    @objc private func startServerIfDown() {
        guard let serverBinary else { return }
        URLSession.shared.dataTask(with: panelRequest("/api/runtime")) { _, _, error in
            if (error as NSError?)?.code == NSURLErrorCannotConnectToHost { DispatchQueue.main.async { launchServer(serverBinary) } }
        }.resume()
    }

    @objc private func toggleLogin() {
        do {
            if SMAppService.mainApp.status == .enabled { try SMAppService.mainApp.unregister() } else { try SMAppService.mainApp.register() }
        } catch { ask("Ayar değiştirilemedi: \(error.localizedDescription)", cancel: false) { _ in } }
        if SMAppService.mainApp.status == .requiresApproval { SMAppService.openSystemSettingsLoginItems() }
    }

    func validateMenuItem(_ item: NSMenuItem) -> Bool {
        if item.action == #selector(startServerIfDown) { return !linked && serverBinary != nil }
        if item.action == #selector(toggleLogin) { item.state = SMAppService.mainApp.status == .enabled ? .on : .off }
        return true
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows: Bool) -> Bool {
        showWindow()
        return true
    }

    // Pencere kapanınca uygulama açık kalır: bildirimler gelmeye devam eder.
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }

    private func showWindow() {
        window.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
    }

    // MARK: Bildirim

    // askPermission macOS sorusundan önce ne olacağını anlatır: soru sağ üstte kısa süre durur, kaçırılırsa macOS reddedilmiş sayar ve bir daha sormaz.
    private func askPermission() {
        guard !asked else { return }
        asked = true
        ask(title: "Ajanlar sana haber verebilsin", text: "Bir cevap onayını beklediğinde ya da bir ajan takıldığında bildirim gelir, tıklayınca ilgili kart açılır. Birazdan macOS sağ üstte izin soracak.", button: "Bildirimleri Aç") {
            self.startGuide(.systemQuestion, "İzin Ver'i seç", "Yukarıdaki sorunun üzerine gel, Seçenekler'e bas ve İzin Ver'i seç.")
            UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound]) { granted, _ in
                DispatchQueue.main.async {
                    self.guide.hide()
                    self.asked = granted // soru kapandıysa sonraki adım ayarlar
                    self.listenIfAllowed()
                }
            }
        }
    }

    // explainDenied izin kapalıyken bir kez sorar; sonrası menüdeki Bildirim Ayarları'ndadır.
    private func explainDenied() {
        guard !guiding, !UserDefaults.standard.bool(forKey: "explainedDenied") else { return }
        UserDefaults.standard.set(true, forKey: "explainedDenied")
        ask(title: "Bildirim izni kapalı", text: "Sistem Ayarları'nı açıp hangi düğmeye basacağını göstereyim.", button: "Göster") { self.openNotificationSettings() }
    }

    private func ask(title: String, text: String, button: String, then: @escaping () -> Void) {
        let alert = NSAlert()
        alert.messageText = title
        alert.informativeText = text
        alert.addButton(withTitle: button)
        alert.addButton(withTitle: "Şimdi Değil")
        alert.beginSheetModal(for: window) { if $0 == .alertFirstButtonReturn { then() } }
    }

    @objc private func openNotificationSettings() {
        NSWorkspace.shared.open(URL(string: "x-apple.systempreferences:com.apple.Notifications-Settings.extension?id=\(Bundle.main.bundleIdentifier ?? "")")!)
        if listening {
            guide.show(.settings, "Bildirimler zaten açık", "AgentShell bildirimlerini bu satırdaki düğmeyle açıp kapatırsın.")
        } else {
            startGuide(.settings, "Bu düğmeyi aç", "“Bildirimlere izin ver” açılınca bu balon kapanır ve bir deneme bildirimi gelir.")
        }
    }

    // startGuide balonu gösterir ve izin verilene dek saniyede bir bakar: kullanıcının uygulamaya dönmesi gerekmez.
    private func startGuide(_ place: Guide.Place, _ title: String, _ text: String) {
        guiding = true
        guide.show(place, title, text)
        permissionTimer?.invalidate()
        let until = Date().addingTimeInterval(5 * 60)
        permissionTimer = Timer.scheduledTimer(withTimeInterval: 1, repeats: true) { timer in
            if Date() > until { timer.invalidate() }
            UNUserNotificationCenter.current().getNotificationSettings { settings in
                if settings.authorizationStatus == .authorized { DispatchQueue.main.async { self.allowed(.authorized) } }
            }
        }
    }

    private func show(_ notice: Notice) {
        let content = UNMutableNotificationContent()
        content.title = notice.title
        content.body = notice.text
        content.userInfo = ["url": notice.url]
        UNUserNotificationCenter.current().add(UNNotificationRequest(identifier: notice.url, content: content, trigger: nil))
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification, withCompletionHandler done: @escaping (UNNotificationPresentationOptions) -> Void) {
        done([.banner, .list])
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse, withCompletionHandler done: @escaping () -> Void) {
        let url = response.notification.request.content.userInfo["url"] as? String
        DispatchQueue.main.async {
            self.showWindow()
            if let url { self.open(path: url) }
            done()
        }
    }

    // open panelde bir yolu açar. Yalnız kendi yollarımız: "/" ile başlamayan ya da "//" ile başlayan adres yok sayılır.
    private func open(path: String) {
        guard path.hasPrefix("/"), !path.hasPrefix("//") else { return }
        guard loaded else { pending = path; return }
        web.callAsyncJavaScript("if (!window.agentshellOpen) return false; window.agentshellOpen(path); return true", arguments: ["path": path], in: nil, in: .page) { result in
            if case .success(let value) = result, value as? Bool == true { return }
            self.web.load(URLRequest(url: address(path)))
        }
    }

    // MARK: Panel

    private func loadPanel() {
        web.load(URLRequest(url: address(pending ?? "/lounge")))
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        guard webView.url?.host == baseURL.host else { return }
        loaded = true
        pending = nil
        island.release()
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        let code = (error as NSError).code
        guard code == NSURLErrorCannotConnectToHost || code == NSURLErrorNetworkConnectionLost || code == NSURLErrorTimedOut else { return }
        loaded = false
        webView.loadHTMLString("""
        <meta name="color-scheme" content="light dark"><body style="font:16px/1.6 -apple-system;display:grid;place-items:center;height:90vh;margin:0">
        <div style="max-width:460px"><h1 style="font-size:22px;margin:0 0 8px">AgentShell sunucusu kapalı</h1>
        <p>Açılınca panel kendiliğinden gelir. Başlatmak için menüden AgentShell &gt; Sunucuyu Başlat'ı seç. Yine açılmazsa sebebi ~/.agentshell/server.log dosyasındadır.</p></div>
        """, baseURL: nil)
        DispatchQueue.main.asyncAfter(deadline: .now() + 3) { if !self.loaded { self.loadPanel() } }
    }

    // Panel dışındaki adresler varsayılan tarayıcıda açılır.
    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction, decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        if action.shouldPerformDownload { return decisionHandler(.download) }
        guard let url = action.request.url, action.targetFrame?.isMainFrame != false, ["http", "https"].contains(url.scheme ?? ""), url.host != baseURL.host || url.port != baseURL.port else { return decisionHandler(.allow) }
        NSWorkspace.shared.open(url)
        decisionHandler(.cancel)
    }

    func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration, for action: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
        if let url = action.request.url, ["http", "https", "vscode", "claude"].contains(url.scheme ?? "") { NSWorkspace.shared.open(url) }
        return nil
    }

    // MARK: Pencereler (confirm, prompt, dosya seçme) ve indirme

    private func ask(_ message: String, cancel: Bool, input: NSTextField? = nil, done: @escaping (Bool) -> Void) {
        let alert = NSAlert()
        alert.messageText = message
        alert.addButton(withTitle: "Tamam")
        if cancel { alert.addButton(withTitle: "Vazgeç") }
        alert.accessoryView = input
        alert.window.initialFirstResponder = input
        alert.beginSheetModal(for: window) { done($0 == .alertFirstButtonReturn) }
    }

    func webView(_ webView: WKWebView, runJavaScriptAlertPanelWithMessage message: String, initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping () -> Void) {
        ask(message, cancel: false) { _ in completionHandler() }
    }

    func webView(_ webView: WKWebView, runJavaScriptConfirmPanelWithMessage message: String, initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping (Bool) -> Void) {
        ask(message, cancel: true, done: completionHandler)
    }

    func webView(_ webView: WKWebView, runJavaScriptTextInputPanelWithPrompt prompt: String, defaultText: String?, initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping (String?) -> Void) {
        let input = NSTextField(frame: NSRect(x: 0, y: 0, width: 300, height: 24))
        input.stringValue = defaultText ?? ""
        ask(prompt, cancel: true, input: input) { completionHandler($0 ? input.stringValue : nil) }
    }

    func webView(_ webView: WKWebView, runOpenPanelWith parameters: WKOpenPanelParameters, initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping ([URL]?) -> Void) {
        let panel = NSOpenPanel()
        panel.allowsMultipleSelection = parameters.allowsMultipleSelection
        panel.canChooseDirectories = parameters.allowsDirectories
        panel.beginSheetModal(for: window) { completionHandler($0 == .OK ? panel.urls : nil) }
    }

    func webView(_ webView: WKWebView, navigationAction: WKNavigationAction, didBecome download: WKDownload) { download.delegate = self }

    func download(_ download: WKDownload, decideDestinationUsing response: URLResponse, suggestedFilename: String, completionHandler: @escaping (URL?) -> Void) {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = suggestedFilename
        panel.beginSheetModal(for: window) { answer in
            guard answer == .OK, let url = panel.url else { return completionHandler(nil) }
            try? FileManager.default.removeItem(at: url) // üzerine yazmayı pencere zaten sordu
            completionHandler(url)
        }
    }

    // MARK: Menü

    @objc private func reload() { if loaded { web.reload() } else { loadPanel() } }
    @objc private func openInBrowser() { NSWorkspace.shared.open(loaded ? web.url ?? baseURL : baseURL) }
    @objc private func zoomIn() { web.pageZoom = min(web.pageZoom + 0.1, 2) }
    @objc private func zoomOut() { web.pageZoom = max(web.pageZoom - 0.1, 0.6) }
    @objc private func zoomReset() { web.pageZoom = 1 }

    private func buildMenu() {
        let bar = NSMenu()
        func add(_ title: String, _ items: [(String, Selector, String)]) {
            let menu = NSMenu(title: title)
            for (name, action, key) in items { menu.addItem(withTitle: name, action: action, keyEquivalent: key) }
            let item = NSMenuItem()
            item.submenu = menu
            bar.addItem(item)
        }
        add("AgentShell", [("Bildirim Ayarları", #selector(openNotificationSettings), ""), ("Mac Açılınca Başlat", #selector(toggleLogin), ""), ("Sunucuyu Başlat", #selector(startServerIfDown), ""), ("AgentShell'i Gizle", #selector(NSApplication.hide(_:)), "h"), ("AgentShell'den Çık", #selector(NSApplication.terminate(_:)), "q")])
        add("Düzen", [("Geri Al", Selector(("undo:")), "z"), ("Yinele", Selector(("redo:")), "Z"), ("Kes", #selector(NSText.cut(_:)), "x"), ("Kopyala", #selector(NSText.copy(_:)), "c"), ("Yapıştır", #selector(NSText.paste(_:)), "v"), ("Tümünü Seç", #selector(NSText.selectAll(_:)), "a")])
        add("Görünüm", [("Yenile", #selector(reload), "r"), ("Geri", #selector(WKWebView.goBack(_:)), "["), ("İleri", #selector(WKWebView.goForward(_:)), "]"), ("Büyüt", #selector(zoomIn), "+"), ("Küçült", #selector(zoomOut), "-"), ("Gerçek Boyut", #selector(zoomReset), "0"), ("Tarayıcıda Aç", #selector(openInBrowser), "O")])
        add("Pencere", [("Kapat", #selector(NSWindow.performClose(_:)), "w"), ("Simge Durumuna Küçült", #selector(NSWindow.performMiniaturize(_:)), "m")])
        NSApp.mainMenu = bar
    }
}

let app = NSApplication.shared
let delegate = AppDelegate()
app.delegate = delegate
app.setActivationPolicy(.regular)
app.run()
