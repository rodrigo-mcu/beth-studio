import BethSSHCore
import Foundation

/// Uma sessão do núcleo Go vista do Swift. Não usa UIKit, para rodar também no
/// Mac (prova/main.swift).
///
/// As funções on* chegam em threads do Go. A saída vai direto ao terminal nessa
/// thread; o resto passa para a principal.
final class SshConnection: NSObject, BethsshDelegateProtocol, @unchecked Sendable {
  struct Handlers {
    /// Desenha e volta: o Go só manda mais depois. Roda na thread do Go.
    var output: @Sendable (ArraySlice<UInt8>) -> Void
    var hostKey: @MainActor (BethsshHostKey) -> Void
    var question: @MainActor (BethsshQuestion) -> Void
    var ready: @MainActor (_ algorithms: String) -> Void
    var close: @MainActor (BethsshResult) -> Void
    /// Assina com o Secure Enclave; roda fora da thread principal porque espera o Face ID.
    var sign: @Sendable (_ data: Data) throws -> Data
  }

  private let handlers: Handlers
  private let lock = NSLock()
  private var session: BethsshSession?

  init(config: BethsshConfig, handlers: Handlers) {
    self.handlers = handlers
    super.init()
    session = BethsshNewSession(config, self)
  }

  // O Go segura este objeto e este objeto segura a sessão. O laço se desfaz em onClose.
  private var current: BethsshSession? {
    lock.lock()
    defer { lock.unlock() }
    return session
  }

  func start() { current?.start() }
  func close() { current?.close() }
  func resize(cols: Int, rows: Int) { current?.resize(cols, rows: rows) }
  /// Ao voltar do segundo plano: a conexão ainda responde?
  func probe() { current?.probe(3000) }

  @discardableResult
  func send(_ bytes: ArraySlice<UInt8>) -> Bool { current?.send(Data(bytes)) ?? false }

  // MARK: BethsshDelegateProtocol

  func onOutput(_ data: Data?) {
    guard let data, !data.isEmpty else { return }
    // `data` aponta para a memória do Go e só vale aqui dentro: copia.
    let bytes = [UInt8](data)
    handlers.output(bytes[...])
    current?.ack(bytes.count)
  }

  func onHostKey(_ key: BethsshHostKey?) {
    guard let key else { return }
    onMain { $0.hostKey(key) }
  }

  func onQuestion(_ q: BethsshQuestion?) {
    guard let q else { return }
    onMain { $0.question(q) }
  }

  func onReady() {
    let algorithms = current?.algorithms() ?? ""
    onMain { $0.ready(algorithms) }
  }

  func onSign(_ r: BethsshSignRequest?) {
    guard let r, let data = r.data else { return }
    let sign = handlers.sign
    nonisolated(unsafe) let request = r
    DispatchQueue.global(qos: .userInitiated).async {
      if let signature = try? sign(data) {
        request.reply(signature)
      } else {
        request.cancel()
      }
    }
  }

  func onClose(_ r: BethsshResult?) {
    lock.lock()
    session = nil
    lock.unlock()
    guard let r else { return }
    onMain { $0.close(r) }
  }

  private func onMain(_ body: @escaping @MainActor (Handlers) -> Void) {
    let handlers = handlers
    nonisolated(unsafe) let run = body
    DispatchQueue.main.async { MainActor.assumeIsolated { run(handlers) } }
  }
}
