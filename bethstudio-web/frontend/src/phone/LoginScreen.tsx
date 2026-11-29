import { useEffect, useState } from "react";
import { Mark } from "./Mark";
import { login, loginNeedsCode } from "./session";

export function LoginScreen({ onIn }: { onIn: () => void }) {
  const [pw, setPw] = useState("");
  const [code, setCode] = useState("");
  const [needCode, setNeedCode] = useState(false);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    void loginNeedsCode().then(setNeedCode);
  }, []);

  const ready = !!pw && (!needCode || code.trim().length >= 6);

  return (
    <form
      className="p-gate"
      onSubmit={(e) => {
        e.preventDefault();
        if (busy || !ready) return;
        setBusy(true);
        setErr("");
        void login(pw, code.trim()).then((problem) => {
          setBusy(false);
          if (problem) {
            setErr(problem);
            setCode("");
            return;
          }
          onIn();
        });
      }}
    >
      <Mark className="p-gate__mark" />
      <h1>Beth Studio</h1>
      <p>
        Entre com a senha do celular que você criou no PC, em Configurações → Celular
        {needCode ? ", e o código de 6 dígitos do app autenticador." : "."}
      </p>
      <input
        type="password"
        autoComplete="current-password"
        placeholder="Senha do celular"
        aria-label="Senha do celular"
        value={pw}
        onChange={(e) => setPw(e.target.value)}
        autoFocus
      />
      {needCode && (
        <input
          inputMode="numeric"
          autoComplete="one-time-code"
          placeholder="Código do autenticador"
          aria-label="Código do autenticador"
          maxLength={7}
          value={code}
          onChange={(e) => setCode(e.target.value.replace(/[^\d ]/g, ""))}
        />
      )}
      <div className="p-gate__err" role="alert">
        {err}
      </div>
      <button type="submit" className="p-send" disabled={busy || !ready}>
        {busy ? "Entrando…" : "Entrar"}
      </button>
    </form>
  );
}
