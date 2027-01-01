package main

// secret_args.go — esconde o que tem cara de segredo numa linha de comando
// antes de ela ir para a tela (sysmon_wsl.go). Na dúvida esconde: um argumento
// a menos na tela não faz falta, uma senha à vista faz.

import (
	"path"
	"regexp"
	"strings"
)

const secretMask = "•••"

// secretWords: pedaços de nome de opção, variável ou campo que guardam segredo.
const secretWords = `(?:pass|pwd|senha|secret|segredo|token|api[_-]?key|(?:access|private|encryption|master|account|shared|license|signing)[_-]?key|credential|creds|auth|bearer|cookie|jwt|signature|dsn|conn(?:ection)?[_-]?str)`

const shellValue = `("(?:\\.|[^"\\])*"?\S*|'[^']*'?\S*|\S+)`

var (
	reSecretName = regexp.MustCompile(`(?i)` + secretWords + `|(?:^|[_-])(?:key|pin)$`)
	reFlagName   = regexp.MustCompile(`^--?[A-Za-z][\w.-]*$`)
	rePEM        = regexp.MustCompile(`(?s)-----BEGIN.*`)
	reURLPass    = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)(?:[^\s/"':@]*:[^\s"']*|[^\s/"'@]*)@`)
	reURLQuery   = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://[^\s"'?#]+[?#])[^\s"']+`)
	reAuthHeader = regexp.MustCompile(`(?i)((?:authorization|cookie)["']?\s*[:=]\s*["']?)[^"']+`)
	reBearer     = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[^\s"']+`)
	rePair       = regexp.MustCompile(`([A-Za-z_][\w.-]*)(["']?\s*[:=]\s*)` + shellValue)
	reFlagValue  = regexp.MustCompile(`(^|\s)(--?[A-Za-z][\w.-]*)(\s+)` + shellValue)
	reEchoPipe   = regexp.MustCompile(`(?i)\b(echo|printf)\s+([^|]*)(\|\s*(?:\S*/)?(?:sudo|su|passwd|chpasswd|docker|podman|gh|openssl|gpg)\b)`)
	reHereString = regexp.MustCompile(`<<<\s*` + shellValue)
	reKnown      = regexp.MustCompile(`\b(?:sk|pk|rk)[-_][\w-]{6,}|\b(?:gh[pousr]|github_pat|glpat|npm|hf|xox[a-z]|dop_v1|pypi|shpat|whsec)[-_][\w-]{6,}|\b(?:AKIA|ASIA)[A-Z0-9]{8,}|\bAIza[\w-]{10,}|\bya29\.[\w.-]+|\beyJ[\w-]{6,}[\w.-]*`)
	reUUID       = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	reLongWord   = regexp.MustCompile(`[A-Za-z0-9+_=-]{16,}`)
	reAlnumRun   = regexp.MustCompile(`[A-Za-z0-9]{16,}`)
	reTokenCount = regexp.MustCompile(`(?i)tokens$`)
	reShortNum   = regexp.MustCompile(`^["']?\d{1,7}["']?$`)
)

// secretArgFlags: opções curtas que só são senha em certos programas.
// O valor vem no argumento seguinte ou colado ("-pSENHA").
var secretArgFlags = map[string][]string{
	"mysql": {"-p"}, "mysqldump": {"-p"}, "mysqladmin": {"-p"}, "mysqlimport": {"-p"},
	"mariadb": {"-p"}, "mariadb-dump": {"-p"}, "mariadb-admin": {"-p"},
	"sshpass": {"-p"}, "redis-cli": {"-a"}, "mongo": {"-p"}, "mongosh": {"-p"}, "mongodump": {"-p"},
	"curl": {"-u", "-U", "-b", "-d", "--user", "--proxy-user", "--data", "--data-raw", "--data-binary", "--data-urlencode", "-F", "--form"},
	"wget": {"--post-data", "--user"}, "http": {"-a"}, "https": {"-a"},
	"ldapsearch": {"-w"}, "ldapmodify": {"-w"}, "ldapadd": {"-w"}, "sqlcmd": {"-P"}, "bcp": {"-P"},
	"openssl": {"-k", "-K"}, "7z": {"-p"}, "7za": {"-p"}, "7zz": {"-p"}, "zip": {"-P"}, "unzip": {"-P"}, "unrar": {"-p"}, "rar": {"-p", "-hp"},
	"smbclient": {"-U"}, "rclone": {"--header"}, "mosquitto_pub": {"-P"}, "mosquitto_sub": {"-P"},
	"ipmitool": {"-P"}, "snmpwalk": {"-c", "-A", "-X"}, "snmpget": {"-c", "-A", "-X"}, "xfreerdp": {"/p:"}, "chpasswd": nil,
	"login": {"-p"}, // docker login, podman login, az login...
}

// secretName: o nome guarda segredo? "--max-tokens 4096" e "--author" não.
func secretName(name, value string) bool {
	low := strings.ToLower(name)
	if reTokenCount.MatchString(low) && reShortNum.MatchString(value) {
		return false
	}
	if low == "pwd" || low == "oldpwd" {
		return !strings.HasPrefix(strings.TrimLeft(value, `"'`), "/")
	}
	return reSecretName.MatchString(notSecret.Replace(low))
}

// notSecret: palavras comuns que contêm "auth" ou "pass" e não guardam segredo.
var notSecret = strings.NewReplacer("authoriz", "auth", "author", "", "bypass", "", "compass", "", "passive", "", "passthrough", "")

// maskArgs: os mesmos argumentos, com os segredos trocados por •••.
func maskArgs(argv []string) []string {
	out := maskFlags(argv)
	for i := range out {
		if strings.Contains(out[i], " ") { // comando inteiro num argumento (sh -c "...")
			out[i] = reEchoPipe.ReplaceAllString(out[i], "$1 "+secretMask+" $3")
			out[i] = reHereString.ReplaceAllString(out[i], "<<< "+secretMask)
			out[i] = strings.Join(maskFlags(strings.Fields(maskText(out[i]))), " ")
		}
		out[i] = maskText(out[i])
	}
	return out
}

// maskFlags: "--senha X", "--senha=X" e as opções curtas de cada programa.
func maskFlags(argv []string) []string {
	out := append([]string(nil), argv...)
	var flags []string
	for i := 0; i < len(out); i++ {
		a := strings.TrimLeft(out[i], `"'(`)
		if f, ok := secretArgFlags[strings.ToLower(path.Base(a))]; ok && !strings.HasPrefix(a, "-") {
			flags = f
			continue
		}
		next := ""
		if i+1 < len(out) {
			next = out[i+1]
		}
		// antes das regras gerais: em "-psenha123" a senha é o resto, não o argumento seguinte
		done := false
		for _, f := range flags {
			if a == f {
				if next != "" && !strings.HasPrefix(next, "-") {
					i++
					out[i] = secretMask
				}
				done = true
				break
			}
			if strings.HasPrefix(a, f) && (!strings.HasPrefix(f, "--") || strings.HasPrefix(a, f+"=")) {
				out[i], done = f+secretMask, true
				break
			}
		}
		if done {
			continue
		}
		if k, v, ok := strings.Cut(a, "="); ok && reFlagName.MatchString("-"+strings.TrimLeft(k, "-")) && secretName(strings.TrimLeft(k, "-"), v) {
			out[i] = k + "=" + secretMask
			continue
		}
		if reFlagName.MatchString(a) && next != "" && !strings.HasPrefix(next, "--") && secretName(strings.TrimLeft(a, "-"), next) {
			i++
			out[i] = secretMask
			continue
		}
	}
	return out
}

// maskText: os segredos dentro de um texto.
func maskText(s string) string {
	s = rePEM.ReplaceAllString(s, secretMask)
	s = reURLPass.ReplaceAllString(s, "${1}"+secretMask+"@")
	s = reURLQuery.ReplaceAllString(s, "${1}"+secretMask)
	s = reAuthHeader.ReplaceAllString(s, "${1}"+secretMask)
	s = reBearer.ReplaceAllString(s, "${1} "+secretMask)
	s = maskPairs(s)
	s = reFlagValue.ReplaceAllStringFunc(s, func(m string) string {
		p := reFlagValue.FindStringSubmatch(m)
		if strings.HasPrefix(p[4], "--") || !secretName(strings.TrimLeft(p[2], "-"), p[4]) {
			return m
		}
		return p[1] + p[2] + p[3] + secretMask
	})
	s = maskKnown(s)
	s = reUUID.ReplaceAllString(s, secretMask)
	return reLongWord.ReplaceAllStringFunc(s, func(w string) string {
		if looksRandom(w) {
			return secretMask
		}
		return w
	})
}

// maskPairs: nome=valor e nome: valor. Um par inocente não engole o seguinte
// ("env=DB_PASS=x"), por isso a busca recomeça logo depois do nome.
func maskPairs(s string) string {
	var b strings.Builder
	for {
		m := rePair.FindStringSubmatchIndex(s)
		if m == nil {
			b.WriteString(s)
			return b.String()
		}
		if secretName(s[m[2]:m[3]], s[m[6]:m[7]]) {
			b.WriteString(s[:m[6]])
			b.WriteString(secretMask)
			s = s[m[7]:]
			continue
		}
		b.WriteString(s[:m[5]])
		s = s[m[5]:]
	}
}

// maskKnown: só os formatos conhecidos de chave (serve para pasta e nome).
func maskKnown(s string) string { return reKnown.ReplaceAllString(s, secretMask) }

// looksRandom: letras e números misturados numa sequência comprida.
func looksRandom(w string) bool {
	mixed := func(x string) bool {
		return strings.ContainsAny(x, "0123456789") && strings.ContainsFunc(x, func(r rune) bool { return r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' })
	}
	for _, run := range reAlnumRun.FindAllString(w, -1) {
		if mixed(run) {
			return true
		}
	}
	return len(w) >= 28 && mixed(w) && strings.ToLower(w) != w && strings.ToUpper(w) != w
}
