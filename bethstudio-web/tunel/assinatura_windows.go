//go:build windows

package tunel

import (
	"errors"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	crypt32          = windows.NewLazySystemDLL("crypt32.dll")
	procCryptMsgGet  = crypt32.NewProc("CryptMsgGetParam")
	procCryptMsgFech = crypt32.NewProc("CryptMsgClose")
)

const cmsgSignerCertInfoParam = 7 // CMSG_SIGNER_CERT_INFO_PARAM

// VerificarAssinatura confere a assinatura Authenticode do arquivo (WinVerifyTrust, sem janela, com revogação da cadeia) e
// que o assinante é o esperado ("Cloudflare, Inc."). Arquivo sem assinatura, adulterado, de cadeia não confiável ou de
// outro assinante: erro.
func VerificarAssinatura(caminho, assinante string) error {
	if err := winVerifyTrust(caminho); err != nil {
		return errors.New("a assinatura digital não vale")
	}
	nome, err := assinanteDoArquivo(caminho)
	if err != nil {
		return errors.New("não consegui ler o assinante do arquivo")
	}
	if nome != assinante {
		return errors.New("o assinante do arquivo não é " + assinante)
	}
	return nil
}

func winVerifyTrust(caminho string) error {
	p, err := windows.UTF16PtrFromString(caminho)
	if err != nil {
		return err
	}
	data := &windows.WinTrustData{
		Size:             uint32(unsafe.Sizeof(windows.WinTrustData{})),
		UIChoice:         windows.WTD_UI_NONE,
		RevocationChecks: windows.WTD_REVOKE_WHOLECHAIN,
		UnionChoice:      windows.WTD_CHOICE_FILE,
		StateAction:      windows.WTD_STATEACTION_VERIFY,
		FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&windows.WinTrustFileInfo{
			Size:     uint32(unsafe.Sizeof(windows.WinTrustFileInfo{})),
			FilePath: p,
		}),
	}
	erro := windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, data)
	data.StateAction = windows.WTD_STATEACTION_CLOSE
	_ = windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, data)
	return erro
}

// assinanteDoArquivo: o nome do certificado do primeiro assinante da assinatura embutida (CryptQueryObject, CryptMsgGetParam).
func assinanteDoArquivo(caminho string) (string, error) {
	p, err := windows.UTF16PtrFromString(caminho)
	if err != nil {
		return "", err
	}
	var loja, msg windows.Handle
	err = windows.CryptQueryObject(windows.CERT_QUERY_OBJECT_FILE, unsafe.Pointer(p), windows.CERT_QUERY_CONTENT_FLAG_PKCS7_SIGNED_EMBED,
		windows.CERT_QUERY_FORMAT_FLAG_BINARY, 0, nil, nil, nil, &loja, &msg, nil)
	if err != nil {
		return "", err
	}
	defer windows.CertCloseStore(loja, 0)
	defer procCryptMsgFech.Call(uintptr(msg))
	var n uint32
	if r, _, e := procCryptMsgGet.Call(uintptr(msg), cmsgSignerCertInfoParam, 0, 0, uintptr(unsafe.Pointer(&n))); r == 0 {
		return "", e
	}
	buf := make([]byte, n)
	if r, _, e := procCryptMsgGet.Call(uintptr(msg), cmsgSignerCertInfoParam, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); r == 0 {
		return "", e
	}
	cert, err := windows.CertFindCertificateInStore(loja, windows.X509_ASN_ENCODING|windows.PKCS_7_ASN_ENCODING, 0, windows.CERT_FIND_SUBJECT_CERT, unsafe.Pointer(&buf[0]), nil)
	if err != nil {
		return "", err
	}
	defer windows.CertFreeCertificateContext(cert)
	tam := windows.CertGetNameString(cert, windows.CERT_NAME_SIMPLE_DISPLAY_TYPE, 0, nil, nil, 0)
	if tam <= 1 {
		return "", syscall.EINVAL
	}
	nome := make([]uint16, tam)
	windows.CertGetNameString(cert, windows.CERT_NAME_SIMPLE_DISPLAY_TYPE, 0, nil, &nome[0], tam)
	return windows.UTF16ToString(nome), nil
}
