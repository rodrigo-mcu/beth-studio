package main

import (
	"testing"
	"time"
)

func TestPhoneLoginAsksCodeWhenAuthenticatorExists(t *testing.T) {
	withTempSecrets(t)
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	withRemote(t, &now)
	phone.limit = &loginLimiter{now: func() time.Time { return now }}

	if !phoneNeedsCode() {
		t.Fatal("com autenticador cadastrado, o celular pede o código")
	}
	if _, err := phone.login("1.1.1.1", "ua", "senha-certa", ""); err == nil || err.Error() != "senha ou código incorretos" {
		t.Fatalf("sem código: %v", err)
	}
	if _, err := phone.login("1.1.1.1", "ua", "errada", codeNow(t, now)); err == nil || err.Error() != "senha ou código incorretos" {
		t.Fatalf("senha errada: %v", err)
	}
	if _, err := phone.login("1.1.1.1", "ua", "senha-certa", codeNow(t, now)); err != nil {
		t.Fatalf("senha e código certos: %v", err)
	}
	if _, err := phone.login("1.1.1.1", "ua", "senha-certa", codeNow(t, now)); err == nil {
		t.Fatal("o mesmo código não vale duas vezes")
	}

	if err := secrets.set("phone_totp", "off"); err != nil {
		t.Fatal(err)
	}
	if phoneNeedsCode() {
		t.Fatal("desligado pelo dono")
	}
	if _, err := phone.login("1.1.1.1", "ua", "senha-certa", ""); err != nil {
		t.Fatalf("desligado: só a senha: %v", err)
	}
}

func TestPhoneLoginWithoutAuthenticatorIsPasswordOnly(t *testing.T) {
	withTempSecrets(t)
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	withRemote(t, &now)
	remote.totp = ""
	phone.limit = &loginLimiter{now: func() time.Time { return now }}
	if phoneNeedsCode() {
		t.Fatal("sem autenticador não há código")
	}
	if _, err := phone.login("1.1.1.1", "ua", "senha-certa", ""); err != nil {
		t.Fatal(err)
	}
}
