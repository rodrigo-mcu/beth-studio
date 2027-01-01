import Foundation
import LocalAuthentication
import Security

/// Chaves e senhas do SSH. Tudo "só neste aparelho, com ele desbloqueado", fora
/// do iCloud e do backup. Nenhuma função devolve segredo ao JavaScript.
enum KeyVault {
  struct VaultError: Error, CustomStringConvertible {
    let status: OSStatus
    var description: String { "Keychain: \(status)" }
  }

  private static let service = "br.com.mcu.bethstudio.ssh"

  // MARK: Chave do Secure Enclave (P-256)

  /// Cria a chave. Assinar pede Face ID ou, se ele falhar, o código do iPhone.
  static func createEnclaveKey(_ name: String) throws {
    guard let access = SecAccessControlCreateWithFlags(
      nil, kSecAttrAccessibleWhenUnlockedThisDeviceOnly, [.privateKeyUsage, .userPresence], nil)
    else { throw VaultError(status: errSecParam) }
    let attributes: [CFString: Any] = [
      kSecAttrKeyType: kSecAttrKeyTypeECSECPrimeRandom,
      kSecAttrKeySizeInBits: 256,
      kSecAttrTokenID: kSecAttrTokenIDSecureEnclave,
      kSecPrivateKeyAttrs: [
        kSecAttrIsPermanent: true,
        kSecAttrApplicationTag: tag(name),
        kSecAttrAccessControl: access,
      ] as [CFString: Any],
    ]
    var error: Unmanaged<CFError>?
    guard SecKeyCreateRandomKey(attributes as CFDictionary, &error) != nil else {
      throw error!.takeRetainedValue() as Error
    }
  }

  /// Ponto X9.63 sem compressão (65 bytes), como o núcleo Go espera; nil se não existe.
  static func enclavePublicKey(_ name: String) throws -> Data? {
    guard let key = try enclaveKey(name, context: nil), let pub = SecKeyCopyPublicKey(key) else { return nil }
    return SecKeyCopyExternalRepresentation(pub, nil) as Data?
  }

  /// Assinatura ECDSA em DER. Mostra o Face ID e espera: nunca na thread principal.
  static func enclaveSign(_ name: String, data: Data, reason: String) throws -> Data {
    let context = LAContext()
    context.localizedReason = reason
    guard let key = try enclaveKey(name, context: context) else { throw VaultError(status: errSecItemNotFound) }
    var error: Unmanaged<CFError>?
    guard let signature = SecKeyCreateSignature(key, .ecdsaSignatureMessageX962SHA256, data as CFData, &error) else {
      throw error!.takeRetainedValue() as Error
    }
    return signature as Data
  }

  static func deleteEnclaveKey(_ name: String) throws {
    try check(SecItemDelete(keyQuery(name) as CFDictionary), allowMissing: true)
  }

  private static func enclaveKey(_ name: String, context: LAContext?) throws -> SecKey? {
    var query = keyQuery(name)
    query[kSecReturnRef] = true
    if let context { query[kSecUseAuthenticationContext] = context }
    var item: CFTypeRef?
    let status = SecItemCopyMatching(query as CFDictionary, &item)
    if status == errSecItemNotFound { return nil }
    try check(status)
    return (item as! SecKey)
  }

  private static func keyQuery(_ name: String) -> [CFString: Any] {
    [
      kSecClass: kSecClassKey,
      kSecAttrKeyType: kSecAttrKeyTypeECSECPrimeRandom,
      kSecAttrTokenID: kSecAttrTokenIDSecureEnclave,
      kSecAttrApplicationTag: tag(name),
    ]
  }

  private static func tag(_ name: String) -> Data { Data("\(service).key.\(name)".utf8) }

  // MARK: Senhas, chaves importadas e chaves de servidor

  /// `protected`: ler pede Face ID ou o código do iPhone.
  static func save(_ secret: Data, as name: String, protected: Bool) throws {
    try delete(name)
    var query = itemQuery(name)
    query[kSecValueData] = secret
    if protected {
      guard let access = SecAccessControlCreateWithFlags(
        nil, kSecAttrAccessibleWhenUnlockedThisDeviceOnly, .userPresence, nil)
      else { throw VaultError(status: errSecParam) }
      query[kSecAttrAccessControl] = access
    } else {
      query[kSecAttrAccessible] = kSecAttrAccessibleWhenUnlockedThisDeviceOnly
    }
    try check(SecItemAdd(query as CFDictionary, nil))
  }

  /// Item protegido mostra o Face ID e espera: nunca na thread principal.
  static func read(_ name: String, reason: String? = nil) throws -> Data? {
    var query = itemQuery(name)
    query[kSecReturnData] = true
    if let reason {
      let context = LAContext()
      context.localizedReason = reason
      query[kSecUseAuthenticationContext] = context
    }
    var item: CFTypeRef?
    let status = SecItemCopyMatching(query as CFDictionary, &item)
    if status == errSecItemNotFound { return nil }
    try check(status)
    return item as? Data
  }

  static func delete(_ name: String) throws {
    try check(SecItemDelete(itemQuery(name) as CFDictionary), allowMissing: true)
  }

  private static func itemQuery(_ name: String) -> [CFString: Any] {
    [
      kSecClass: kSecClassGenericPassword,
      kSecAttrService: service,
      kSecAttrAccount: name,
      kSecAttrSynchronizable: false,
    ]
  }

  private static func check(_ status: OSStatus, allowMissing: Bool = false) throws {
    if status == errSecSuccess || (allowMissing && status == errSecItemNotFound) { return }
    throw VaultError(status: status)
  }
}
