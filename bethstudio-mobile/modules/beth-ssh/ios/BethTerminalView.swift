import BethSSHCore
import ExpoModulesCore
import SwiftTerm
import UIKit

/// O terminal. Senha, 2FA e chave do servidor são perguntados aqui, em caixas
/// do sistema: nada disso, nem os bytes do terminal, passa pelo JavaScript.
final class BethTerminalView: ExpoView, TerminalViewDelegate {
  /// { state: "ready" | "closed", code?, exitStatus?, detail? }
  let onState = EventDispatcher()

  private let terminal = TerminalView(frame: .zero, font: nil, options: TerminalOptions(scrollback: 5000))
  private var connection: SshConnection?
  private weak var prompt: UIAlertController?
  /// O último tamanho que o SwiftTerm avisou.
  private var size = (cols: 80, rows: 25)

  nonisolated static let enclaveKeyName = "dev"
  private static let knownHostsItem = "known_hosts"

  required init(appContext: AppContext? = nil) {
    super.init(appContext: appContext)
    clipsToBounds = true
    terminal.terminalDelegate = self
    terminal.nativeBackgroundColor = UIColor(red: 0.04, green: 0.07, blue: 0.13, alpha: 1)
    terminal.nativeForegroundColor = UIColor(white: 0.9, alpha: 1)
    addSubview(terminal)
    NotificationCenter.default.addObserver(
      self, selector: #selector(becameActive), name: UIApplication.didBecomeActiveNotification, object: nil)
  }

  deinit { connection?.close() }

  override func layoutSubviews() {
    super.layoutSubviews()
    terminal.frame = bounds
  }

  @objc private func becameActive() { connection?.probe() }

  // MARK: Comandos

  func connect(host: String, port: Int, user: String, command: String) throws {
    disconnect()
    guard let config = BethsshNewConfig() else { return }
    config.host = host
    config.port = port
    config.user = user
    config.command = command
    config.cols = size.cols
    config.rows = size.rows
    config.knownHosts = try KeyVault.read(Self.knownHostsItem).map { String(decoding: $0, as: UTF8.self) } ?? ""
    if let key = try KeyVault.enclavePublicKey(Self.enclaveKeyName) { try config.addExternalP256(key) }

    let feed = terminal.feedSender
    let reason = "Entrar em \(host)"
    // Uma sessão antiga que ainda termina não pode mexer na tela da nova.
    var mine: SshConnection?
    let isCurrent: @MainActor (BethTerminalView?) -> BethTerminalView? = { view in
      view?.connection === mine ? view : nil
    }
    let c = SshConnection(config: config, handlers: .init(
      output: { feed.feed(byteArray: $0) },
      hostKey: { [weak self] key in isCurrent(self)?.show(hostKey: key) ?? key.reject() },
      question: { [weak self] q in isCurrent(self)?.show(question: q) ?? q.cancel() },
      ready: { [weak self] algorithms in
        guard let view = isCurrent(self) else { return }
        view.onState(["state": "ready", "detail": algorithms])
        _ = view.terminal.becomeFirstResponder()
      },
      close: { [weak self] r in
        defer { mine = nil }
        guard let view = isCurrent(self) else { return }
        view.connection = nil
        view.prompt?.dismiss(animated: true)
        view.onState(["state": "closed", "code": r.code, "exitStatus": r.exitStatus, "detail": r.message])
      },
      sign: { try KeyVault.enclaveSign(Self.enclaveKeyName, data: $0, reason: reason) }
    ))
    mine = c
    connection = c
    c.start()
  }

  func disconnect() { connection?.close() }

  // MARK: Perguntas

  private func show(hostKey key: BethsshHostKey) {
    switch Int64(key.state) {
    case BethsshHostKeyUnknown:
      ask(
        title: "Servidor novo", text: "\(key.address)\n\(key.keyType)\n\(key.fingerprint)",
        actions: [
          UIAlertAction(title: "Cancelar", style: .cancel) { _ in key.reject() },
          UIAlertAction(title: "Confiar", style: .default) { _ in
            do {
              let old = try KeyVault.read(Self.knownHostsItem) ?? Data()
              try KeyVault.save(old + Data((key.line + "\n").utf8), as: Self.knownHostsItem, protected: false)
              key.accept()
            } catch {
              key.reject() // sem guardar, a próxima troca passaria despercebida
            }
          },
        ], onFailure: { key.reject() })
    case BethsshHostKeyChanged:
      ask(
        title: "A chave do servidor mudou",
        text: "A conexão foi recusada.\n\nSalva: \(key.savedFingerprint)\nAgora: \(key.fingerprint)",
        actions: [UIAlertAction(title: "Fechar", style: .cancel)], onFailure: {})
    default: break
    }
  }

  private func show(question q: BethsshQuestion) {
    let isPassword = Int64(q.kind) == BethsshQuestionPassword
    let alert = ask(
      title: isPassword ? (q.retry ? "Senha recusada. Tente de novo" : "Senha") : "O servidor pergunta",
      text: [q.title, q.instruction, q.prompt].filter { !$0.isEmpty }.joined(separator: "\n"),
      actions: [], onFailure: { q.cancel() })
    alert.addTextField { $0.isSecureTextEntry = !q.echo }
    alert.addAction(UIAlertAction(title: "Cancelar", style: .cancel) { _ in q.cancel() })
    alert.addAction(UIAlertAction(title: "OK", style: .default) { [weak alert] _ in
      q.reply(alert?.textFields?.first?.text ?? "")
    })
  }

  @discardableResult
  private func ask(
    title: String, text: String, actions: [UIAlertAction], onFailure: @escaping () -> Void
  ) -> UIAlertController {
    let alert = UIAlertController(title: title, message: text, preferredStyle: .alert)
    actions.forEach(alert.addAction)
    prompt = alert
    DispatchQueue.main.async { [weak self] in
      guard let top = self?.appContext?.utilities?.currentViewController() else { return onFailure() }
      top.present(alert, animated: true)
    }
    return alert
  }

  // MARK: TerminalViewDelegate

  func send(source: TerminalView, data: ArraySlice<UInt8>) { connection?.send(data) }
  func sizeChanged(source: TerminalView, newCols: Int, newRows: Int) {
    size = (newCols, newRows)
    connection?.resize(cols: newCols, rows: newRows)
  }
  func setTerminalTitle(source: TerminalView, title: String) {}
  func hostCurrentDirectoryUpdate(source: TerminalView, directory: String?) {}
  func scrolled(source: TerminalView, position: Double) {}
  func rangeChanged(source: TerminalView, startY: Int, endY: Int) {}
  func requestOpenLink(source: TerminalView, request: TerminalLinkRequest) {}
  // O servidor não alcança a área de transferência por OSC 5522. A política padrão do SwiftTerm já nega; aqui fica explícito.
  func kittyClipboardCapabilities(source: TerminalView) -> KittyClipboardCapabilities { [] }
}
