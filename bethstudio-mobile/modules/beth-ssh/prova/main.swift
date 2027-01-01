// Prova no Mac, sem iPhone: o mesmo SshConnection.swift do app, o núcleo Go pelo
// gomobile (alvo macos), o parser do SwiftTerm e o Secure Enclave do Mac, contra
// um sshd de verdade só em 127.0.0.1 (prova/run.sh). Mede vazão e memória.
import BethSSHCore
import CryptoKit
import Darwin
import Foundation

setvbuf(stdout, nil, _IOLBF, 0)
let env = ProcessInfo.processInfo.environment
let port = Int(env["PROVA_PORT"]!)!
let user = env["USER"]!
let keyFile = URL(fileURLWithPath: env["PROVA_KEY"]!)

func memoryMB() -> Double {
  var info = task_vm_info_data_t()
  var count = mach_msg_type_number_t(MemoryLayout<task_vm_info_data_t>.size / MemoryLayout<integer_t>.size)
  _ = withUnsafeMutablePointer(to: &info) {
    $0.withMemoryRebound(to: integer_t.self, capacity: Int(count)) {
      task_info(mach_task_self_, task_flavor_t(TASK_VM_INFO), $0, &count)
    }
  }
  return Double(info.phys_footprint) / 1_048_576
}

func fail(_ text: String) -> Never { print("FALHOU: \(text)"); exit(1) }

// A chave do Enclave não sai dele: o arquivo guarda só a referência cifrada.
let enclave: SecureEnclave.P256.Signing.PrivateKey = try {
  if let d = try? Data(contentsOf: keyFile) { return try .init(dataRepresentation: d) }
  let k = try SecureEnclave.P256.Signing.PrivateKey()
  try k.dataRepresentation.write(to: keyFile)
  return k
}()
let publicKey = enclave.publicKey.x963Representation
if CommandLine.arguments.contains("chave") {
  var error: NSError?
  print(BethsshPublicLineP256(publicKey, "prova", &error))
  exit(error == nil ? 0 : 1)
}

final class Output: @unchecked Sendable {
  private let lock = NSLock()
  private var tail: [UInt8] = []
  private var count = 0
  let terminal: HeadlessTerminal?
  init(terminal: Bool) {
    self.terminal = terminal ? HeadlessTerminal(options: TerminalOptions(cols: 120, rows: 40, scrollback: 5000)) { _ in } : nil
  }
  func add(_ b: ArraySlice<UInt8>) {
    terminal?.terminal.feed(buffer: b)
    lock.lock(); count += b.count; tail = Array((tail + b).suffix(4096)); lock.unlock()
  }
  var bytes: Int { lock.lock(); defer { lock.unlock() }; return count }
  var text: String { lock.lock(); defer { lock.unlock() }; return String(decoding: tail, as: UTF8.self) }
}

@MainActor var knownHosts = ""
@MainActor var alive = 0

@MainActor
func run(_ command: String, terminal: Bool = false, hold: Bool = false, ready: ((SshConnection) -> Void)? = nil) async
  -> (code: Int, exit: Int, out: Output, algorithms: String)
{
  let config = BethsshNewConfig()!
  config.host = "127.0.0.1"; config.port = port; config.user = user
  config.command = command; config.cols = 120; config.rows = 40; config.knownHosts = knownHosts
  try! config.addExternalP256(publicKey)
  let out = Output(terminal: terminal)
  var algorithms = ""
  var connection: SshConnection!
  return await withCheckedContinuation { done in
    connection = SshConnection(config: config, handlers: .init(
      output: { out.add($0) },
      hostKey: { k in
        if Int64(k.state) == BethsshHostKeyUnknown { knownHosts += k.line + "\n"; k.accept() }
      },
      question: { $0.cancel() },
      ready: { a in algorithms = a; ready?(connection) },
      close: { r in
        if r.code != Int(BethsshCloseExit) { print("  fim: código \(r.code) \(r.message)") }
        connection = nil
        done.resume(returning: (r.code, r.exitStatus, out, algorithms))
      },
      sign: { try enclave.signature(for: $0).derRepresentation }
    ))
    connection.start()
  }
}

@MainActor
func main() async {
  print(String(format: "memória ao começar: %.1f MB", memoryMB()))

  var r = await run("printf '%s ' \"$TERM\"; stty size; exit 7")
  guard r.code == 0, r.exit == 7, r.out.text.contains("xterm-256color 40 120") else { fail("shell: \(r)") }
  print("OK  login com o Secure Enclave, PTY, tamanho e código de saída; \(r.algorithms)")

  r = await run("read l; echo \"lido:$l\"; stty size", ready: { c in
    c.resize(cols: 90, rows: 20)
    c.send(ArraySlice("acentuação ✓\n".utf8))
  })
  guard r.out.text.contains("lido:acentuação ✓"), r.out.text.contains("20 90") else { fail("entrada: \(r.out.text)") }
  print("OK  entrada UTF-8 e mudança de tamanho")

  knownHosts = knownHosts.replacingOccurrences(of: "127.0.0.1", with: "outro")
  r = await run("true")
  guard r.code == 0 else { fail("segundo servidor") }

  let good = knownHosts
  let fields = good.split(separator: "\n").last!.split(separator: " ").map(String.init)
  let fake = Curve25519.Signing.PrivateKey().publicKey.rawRepresentation
  let blob = Data([0, 0, 0, 11]) + Data("ssh-ed25519".utf8) + Data([0, 0, 0, 32]) + fake
  knownHosts = "\(fields[0]) ssh-ed25519 \(blob.base64EncodedString())\n"
  r = await run("true")
  guard r.code == Int(BethsshCloseHostKeyChanged) else { fail("chave trocada aceita") }
  print("OK  chave do servidor trocada: recusada")
  knownHosts = good

  let size = 200 << 20
  for terminal in [false, true] {
    let text = "yes '0123456789 abcdefghijklmnopqrstuvwxyz \u{1b}[32mverde\u{1b}[0m fim' | head -c \(size)"
    let t0 = Date()
    r = await run(text, terminal: terminal)
    let s = Date().timeIntervalSince(t0)
    guard r.code == 0, r.out.bytes >= size else { fail("vazão: \(r.out.bytes) bytes") }
    print(String(format: "OK  200 MB %@: %.0f MB/s; memória depois %.1f MB",
      terminal ? "Go -> Swift -> parser do SwiftTerm" : "Go -> Swift", Double(r.out.bytes) / 1_048_576 / s, memoryMB()))
  }

  let before = memoryMB()
  let opened = DispatchSemaphore(value: 0)
  var open: [SshConnection] = []
  let tasks = (0..<3).map { _ in
    Task { await run("yes linha de texto comum | head -c 3000000; exec cat", terminal: true, ready: { open.append($0); opened.signal() }) }
  }
  while open.count < 3 { try? await Task.sleep(for: .milliseconds(50)) }
  try? await Task.sleep(for: .seconds(2))
  print(String(format: "memória com 3 sessões abertas e 5.000 linhas em cada: %.1f MB (antes %.1f)", memoryMB(), before))

  // ida e volta de uma tecla pelo caminho inteiro
  let c = open[0]
  open.forEach { $0.probe() }
  c.send(ArraySlice("x".utf8))
  open.forEach { $0.close() }
  for t in tasks { _ = await t.value }
  open = []

  for _ in 0..<200 { _ = await run("true") }
  let base = memoryMB()
  for _ in 0..<200 { _ = await run("true") }
  print(String(format: "400 conexões abertas e fechadas: %.1f MB na 200ª, %.1f MB na 400ª", base, memoryMB()))
  print("TUDO OK")
  exit(0)
}

Task { await main() }
dispatchMain()
