// Sunucuyu uygulamadan bağımsız başlatır: uygulama kapanınca sunucu çalışmaya devam eder.
import Foundation

// serverBinary build.sh'ın Info.plist'e yazdığı sunucu yoludur; uygulama başka klasöre taşınsa da bulunur. Dosya yoksa ya da başka bir adres verildiyse
// (AGENTSHELL_URL) nil'dir: o zaman uygulama sunucu başlatmaz.
let serverBinary: String? = {
    guard ProcessInfo.processInfo.environment["AGENTSHELL_URL"] == nil, let path = Bundle.main.object(forInfoDictionaryKey: "AgentShellServer") as? String else { return nil }
    return FileManager.default.isExecutableFile(atPath: path) ? path : nil
}()

// starting henüz çıkmamış son başlatmadır: takılan bir kabuk varken yenisi açılmaz.
private var starting: DispatchSourceProcess?

// launchServer sunucuyu kendi oturumunda açar. Giriş kabuğundan geçer: Finder'ın verdiği ortamda docker, go ve node bulunmaz, kartlar açılamazdı.
func launchServer(_ binary: String) {
    guard starting == nil else { return }
    let log = NSHomeDirectory() + "/.agentshell/server.log"
    try? FileManager.default.createDirectory(atPath: (log as NSString).deletingLastPathComponent, withIntermediateDirectories: true)
    var files: posix_spawn_file_actions_t?
    posix_spawn_file_actions_init(&files)
    defer { posix_spawn_file_actions_destroy(&files) }
    posix_spawn_file_actions_addopen(&files, 0, "/dev/null", O_RDONLY, 0)
    posix_spawn_file_actions_addopen(&files, 1, log, O_WRONLY | O_CREAT | O_APPEND, 0o600)
    posix_spawn_file_actions_adddup2(&files, 1, 2)
    var attributes: posix_spawnattr_t?
    posix_spawnattr_init(&attributes)
    defer { posix_spawnattr_destroy(&attributes) }
    // SETSID: yoksa uygulama kapanınca macOS aynı süreç grubundaki sunucuyu da kapatır.
    posix_spawnattr_setflags(&attributes, Int16(POSIX_SPAWN_SETSID | POSIX_SPAWN_CLOEXEC_DEFAULT))
    let command = ["/bin/zsh", "-lic", "cd \"$(dirname \"$0\")\" && exec \"$0\" server", binary]
    var argv: [UnsafeMutablePointer<CChar>?] = command.map { strdup($0) } + [nil]
    defer { argv.forEach { free($0) } }
    var pid: pid_t = 0
    guard posix_spawn(&pid, "/bin/zsh", &files, &attributes, &argv, environ) == 0 else { return }
    let source = DispatchSource.makeProcessSource(identifier: pid, eventMask: .exit, queue: .main)
    source.setEventHandler {
        waitpid(pid, nil, WNOHANG) // yoksa biten süreç uygulama kapanana kadar listede kalır
        source.cancel()
        starting = nil
    }
    source.resume()
    starting = source
}
