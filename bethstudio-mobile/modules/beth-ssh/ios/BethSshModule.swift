import BethSSHCore
import ExpoModulesCore

public final class BethSshModule: Module {
  public func definition() -> ModuleDefinition {
    Name("BethSsh")

    // Só existe no Info.plist do build de prova (scripts/ios-ssh-prova.sh).
    Constant("devScreen") {
      Bundle.main.object(forInfoDictionaryKey: "BethSshDevScreen") as? Bool ?? false
    }

    // A linha do authorized_keys da chave de teste no Secure Enclave, criada se faltar.
    AsyncFunction("devPublicKey") { () -> String in
      let name = BethTerminalView.enclaveKeyName
      if try KeyVault.enclavePublicKey(name) == nil { try KeyVault.createEnclaveKey(name) }
      var error: NSError?
      let line = BethsshPublicLineP256(try KeyVault.enclavePublicKey(name), "beth-studio-iphone", &error)
      if let error { throw error }
      return line
    }

    AsyncFunction("devDeleteKey") { try KeyVault.deleteEnclaveKey(BethTerminalView.enclaveKeyName) }

    View(BethTerminalView.self) {
      Events("onState")

      AsyncFunction("connect") { (view: BethTerminalView, host: String, port: Int, user: String, command: String) in
        try view.connect(host: host, port: port, user: user, command: command)
      }
      AsyncFunction("disconnect") { (view: BethTerminalView) in view.disconnect() }
    }
  }
}
