# Publicação do app nativo (Android e iOS)

Guia para gerar os builds e distribuir internamente, sem custo para o usuário
final. Escrito em 2026-10-18.

> **Estado em 2026-12-11: versão 1.0.0 com demonstração e assinatura (veja "App Store" abaixo). Antes, em 2026-12-10: iOS no TestFlight.** O app é gerado e enviado no
> Mac da MCU, sem EAS, com `scripts/ios-testflight.sh --upload` (só
> `--upload-only <arquivo.ipa>` para reenviar um `.ipa`). O script lê as
> credenciais de `~/credenciais-apple/apple-api.env`, fora do repositório
> (regra "Secrets and signing" do `AGENTS.md`), e usa a assinatura gerenciada
> do Xcode com a chave da API do App Store Connect. O número do build é, por
> padrão, a hora em minutos Unix (`BUILD_NUMBER`). Os builds vão ao grupo
> interno MCU do TestFlight; em 2026-12-10 foram 29948227, 29948405,
> 29948949 e 29948999, e a versão chegou a 0.2.7. O `altool` pode sair com 0
> depois de um envio que falhou, então o script só considera enviado com saída
> 0 **e** a linha "UPLOAD SUCCEEDED"; senão, termina com erro. Os passos de
> EAS abaixo não são o caminho usado hoje.
>
> **iOS, 2026-12-31: 1.0.0 (29979077)** enviado ao TestFlight (commit 835cc45; modo de áudio que não para
> outros apps ao abrir: confirmado pelo Rodrigo no iPhone com o YouTube). Depois, **1.0.0 (29979469)** (commit ebe14a1;
> Painel no menu ⋮ da lista nativa) e **1.0.0 (29979526)** (commit b800b83; chat nativo em teste, desligado por padrão,
> ainda sem conferência no aparelho), no mesmo dia, com uns 4 GB livres no Mac e a DerivedData anterior. O Homebrew do mac12 está sem `npm` e sem CocoaPods:
> o build usa cópias próprias em `~/bethstudio-build/tools` (`pods-setup.sh` refaz o CocoaPods 1.17.0 no
> Ruby do sistema). Rodar com `~/bethstudio-build/ios-run.sh --upload`, que faz `npm ci`, tipos e testes
> antes de compilar o clone `~/bethstudio-ios-src` (antes: `git checkout -- bethstudio-mobile/package.json`,
> que o prebuild altera, e `git pull --ff-only`). Precisa de uns 5 GB livres no disco interno. O disco de
> rede (`/Volumes/MCUDevDisk`) estava a 8 MB/s, lento demais para compilar.
>
> **Android, 2026-12-19: primeiro APK/AAB de release**, gerado no Mac da MCU
> sem EAS por `scripts/android-release.sh` (veja [Android no Mac](#android-no-mac-mac12-2026-12-19)).
> Ainda não foi instalado em nenhum aparelho. A distribuição interna é pelo
> Firebase App Distribution do projeto `sistema-mcu-inte` (veja
> [Distribuir pelo Firebase App Distribution](#distribuir-pelo-firebase-app-distribution-nosso-firebase)).

## Android no Mac (mac12, 2026-12-19)

Decisão do Rodrigo: o Android é compilado no Mac mini da MCU, como o iOS.
Sem EAS e sem conta Expo.

**Assinatura (fora do repositório).** A keystore de release fica só no Mac,
em `~/credenciais-android/` (pasta 700, arquivos 600):
`bethstudio-upload.jks` (PKCS12, RSA 4096, alias `bethstudio-upload`,
validade de 10000 dias) e `android-signing.env`, com
`BETHSTUDIO_UPLOAD_STORE_FILE`, `BETHSTUDIO_UPLOAD_STORE_PASSWORD`,
`BETHSTUDIO_UPLOAD_KEY_ALIAS` e `BETHSTUDIO_UPLOAD_KEY_PASSWORD`. A senha foi
gerada ao acaso e existe só nesse arquivo. **Faça backup dessa pasta** (no
cofre de credenciais da MCU, nunca no git): sem essa chave não dá para
atualizar o app já instalado (o Android recusa uma versão assinada com outra
chave). O SHA-256 do certificado (valor público, serve para conferir) é
`01:9B:C4:71:F9:35:7B:79:25:B7:55:E6:A9:2A:59:D6:E8:73:AA:BD:6D:8D:AE:0E:78:98:D6:DA:9F:0F:F1:4F`.
Se o app for para o Google Play com "Play App Signing", esta passa a ser a
chave de upload.

**O que o repositório tem para isso:**

- `plugins/withAndroidReleaseSigning.js`: o `expo prebuild` gera o release
  assinado com a chave de depuração; o plugin cria a configuração `release`
  lida das propriedades do Gradle acima (só os nomes ficam no repositório).
  Sem elas, o release continua com a chave de depuração.
- `plugins/withAndroidNdkVersion.js`: o React Native 0.86 pede o NDK
  27.1.12297006 e o Gradle tenta baixá-lo para dentro do SDK. O SDK do Mac é
  compartilhado e já tem o 27.2.12479018; o download para lá deixou um NDK
  quebrado (sem `source.properties`), que foi apagado. O plugin usa a versão da
  propriedade `BETHSTUDIO_NDK_VERSION`, que o script preenche com o NDK
  completo mais novo do SDK.
- `scripts/android-release.sh`: `npm ci`, `expo prebuild -p android --clean`,
  `gradlew assembleRelease bundleRelease` (sem daemon, compilador Kotlin no
  mesmo processo, Metaspace de 1,5 GB porque o padrão de 512 MB estourou no
  lint), cópia para `/usr/local/mcu/_backup/bethstudio-android/`,
  `apksigner verify` e SHA-256. Recusa keystore dentro do repositório.
- `package-lock.json` sincronizado: o `npm ci` recusava o lock antigo
  (faltavam `@emnapi/core` e `@emnapi/runtime` 1.11.3, dependências opcionais
  de desenvolvimento).

**Armadilhas do mac12 (2026-12-19):**

- O disco interno tinha ~4 GB livres e o primeiro build chegou a deixá-lo com
  100 MB. Um `GRADLE_USER_HOME` direto no NFS (`/Volumes/MCUDevDisk`) não
  funciona (o Gradle não consegue criar os diretórios do cache). O que
  funcionou: uma imagem de disco APFS (sparse bundle) guardada no NFS e
  montada no Mac, com o clone, o `GRADLE_USER_HOME` e o `TMPDIR` dentro dela.
- O `npm` do Homebrew estava quebrado (o link aponta para
  `/opt/homebrew/lib/node_modules/npm`, que não existe). Foi usado um npm
  10.9.4 baixado para a pasta de trabalho (`tools/npm`), sem mexer no Homebrew.
- Não há CMake no SDK. Para não deixar o Gradle baixá-lo para dentro do SDK
  compartilhado, foi usado o CMake 3.22.1 oficial da Kitware numa pasta
  própria, passado em `CMAKE_DIR` (o script grava `cmake.dir` no
  `android/local.properties`). O `ninja` vem do Homebrew.
- JDK 17: `openjdk@17` do Homebrew (o `java_home` padrão é o JDK 24).
- O Android SDK (`/usr/local/mcu/android-sdk`) aponta para o NFS
  (`/Volumes/MCUDevDisk/repo/.mcu-local/android-sdk`), não para o disco interno.

**Comandos (por ssh, do jeito que funcionou):**

```bash
W=~/bethstudio-build                      # pasta de trabalho própria
# só na primeira vez: a imagem (30 GB no máximo, cresce conforme o uso) e o clone
#   hdiutil create -size 30g -type SPARSEBUNDLE -fs APFS -volname BethAndroidBuild \
#     /Volumes/MCUDevDisk/bethstudio-build/work.sparsebundle
#   (depois de montar) git clone --depth 1 --filter=blob:none --sparse <origin> $W/vol/beth-studio
#   && git -C $W/vol/beth-studio sparse-checkout set bethstudio-mobile
hdiutil attach -nobrowse -mountpoint $W/vol /Volumes/MCUDevDisk/bethstudio-build/work.sparsebundle
cd $W/vol/beth-studio && git pull --ff-only
cd bethstudio-mobile
GRADLE_USER_HOME=$W/vol/gradle-home TMPDIR=$W/vol/tmp \
CMAKE_DIR=$W/tools/cmake-3.22.1 PATH="$W/tools/bin:$PATH" \
  scripts/android-release.sh
hdiutil detach $W/vol
```

Saída: `/usr/local/mcu/_backup/bethstudio-android/BethStudio-<versão>-<versionCode>.apk`
e `.aab`. Por padrão só `arm64-v8a` (todos os celulares Android atuais;
`ANDROID_ABIS=arm64-v8a,armeabi-v7a` para aparelhos 32 bits antigos, com mais
tempo e disco). O `versionCode` vem do `app.json` (`android.versionCode`):
**suba-o a cada APK distribuído**, senão o Android não instala por cima.

**Primeiro build (2026-12-19, commit 09253ea + estas mudanças):** 1.0.0,
`versionCode` 1, 20 min de Gradle (com o download das dependências). APK de
54,8 MB (`BethStudio-1.0.0-1.apk`, SHA-256
`a0a95c30b9e5eab7a0c12677cfeb1388867d8befeef7ea9c7a87795a8667f6c2`) e AAB de
40,6 MB (SHA-256 `6be438fa4cd3db4ed6f2bd6335513186ce4414db5556028f72013f7239c37c7d`).
Conferido com `aapt dump badging` e `apksigner verify`: pacote
`br.com.mcu.bethstudio`, minSdk 24, targetSdk 36, assinatura v2 com o
certificado acima, só `arm64-v8a`; sem `SYSTEM_ALERT_WINDOW` nem
`READ/WRITE_EXTERNAL_STORAGE`; `expo.modules.audio.service.AudioRecordingService`
com `foregroundServiceType="microphone"`; sem `usesCleartextTraffic`. Além das
permissões listadas em 3.2, o APK pede `CAMERA` (QR code), `com.android.vending.BILLING`
(`expo-iap`), `USE_BIOMETRIC`/`USE_FINGERPRINT` (`expo-secure-store`),
`WAKE_LOCK`, `ACCESS_NETWORK_STATE` e `ACCESS_WIFI_STATE`.

**Não validado no Android:** instalar e abrir num aparelho, tudo do
[checklist](#6-checklist-para-testar-no-aparelho-nada-disso-foi-feito-ainda),
e o `expo-iap` no Android (Google Play Billing; o app não está no Play
Console). Pelo `src/billing/access.ts` (`billingApplies`) a assinatura só vale
no iOS: no Android a conexão ao PC é livre, sem tela de assinatura; conferir
isso no aparelho.

### Distribuir pelo Firebase App Distribution (nosso Firebase)

O caminho interno de distribuição do Android é o **Firebase App Distribution**
do projeto `sistema-mcu-inte` (número `475776412699`), o mesmo que o app Mobi
usa: os testadores recebem o APK no app **App Tester** do Firebase, sem conta
Google Play. O grupo de testadores `internos` é do projeto e serve aos dois
apps.

**O que precisa existir uma vez (fora do repositório):**

1. O app Android do Beth Studio cadastrado no projeto: Firebase Console ->
   Configurações do projeto -> Seus apps -> Adicionar app -> Android, pacote
   `br.com.mcu.bethstudio`. Não é preciso `google-services.json` para o App
   Distribution; anote o **App ID** (`1:475776412699:android:...`).
2. No Mac, `~/credenciais-google/firebase-bethstudio.env` (pasta e arquivo
   fora do git, como manda "Secrets and signing" no `AGENTS.md`):
   `FIREBASE_APP_ID=1:475776412699:android:...` e, se quiser padrão,
   `FIREBASE_GROUPS=internos`. O script reaproveita `FIREBASE_JSON_KEY`
   (padrão `~/credenciais-google/play-deploy.json`) e `FIREBASE_PROJECT_NUMBER`
   de `~/credenciais-google/firebase.env`, a mesma service account do Mobi
   (precisa do papel "Firebase App Distribution Admin" e da API Firebase App
   Distribution ativada). O script ignora o `FIREBASE_APP_ID` do `firebase.env`
   (é o do Mobi) e nunca imprime chave nem token.

**Enviar, no Mac (ou por ssh):**

```bash
cd bethstudio-mobile
scripts/android-firebase.sh --releases       # diagnóstico: releases no Firebase
scripts/android-firebase.sh --list-groups    # diagnóstico: grupos de testadores
CONFIRMO_UPLOAD=1 scripts/android-firebase.sh \
  --apk /usr/local/mcu/_backup/bethstudio-android/BethStudio-1.0.0-1.apk \
  --notes "Primeira versão Android (1.0.0, versionCode 1)"
```

Por padrão o destino é o `FIREBASE_GROUPS` do `firebase-bethstudio.env`;
`--groups internos` / `--testers a@x.com,b@y.com` escolhem outro destino, e
sem nenhum dos dois o envio recusa (o release ficaria sem distribuição).
Depois de distribuir, o script apaga os releases antigos e mantém só o mais
novo (`--keep N`; `--keep 0` não apaga). Usa a API REST por
`scripts/firebase_distribute.py` (python3 + openssl), sem Firebase CLI.

**Suba o `android.versionCode` do `app.json` a cada APK distribuído**: com o
mesmo número o App Tester mostra o release novo como "mesma versão" e o
aparelho não oferece a atualização.

## App Store (versão 1.0.0, 2026-12-11)

Decisões do Rodrigo: publicar na App Store; o revisor entra pelo **modo
demonstração** (sem expor os terminais reais); assinatura **semestral**
auto-renovável **Beth Studio Pro**, com **14 dias grátis**; a demonstração é
sempre grátis. O preço é definido na App Store Connect (base nos EUA, os
outros territórios pela equalização da Apple) e a loja mostra o valor local:
textos do app, da ficha e da documentação dizem só "assinatura semestral",
sem valor fixo. A assinatura é descrita como acesso completo ao app; nenhum
texto promete túnel hospedado (ainda não existe). Até 2026-12-11 o plano era
anual; o Rodrigo trocou para semestral em 2026-12-12. Versão **1.0.0**: é a primeira
versão pública na loja, com cobrança; a numeração 0.x era do TestFlight
interno. O Beth Studio para Windows continua gratuito.

**No app** (detalhes em [`ARQUITETURA.md`](ARQUITETURA.md#demonstração-e-assinatura-app-100-2026-12-11)):
"Ver demonstração" na primeira tela; conectar ao PC sem assinatura abre a
tela de assinatura. Produto `br.com.mcu.bethstudio.pro.anual` (o id ficou
com "anual" porque id de produto não muda; a duração é de 6 meses), pelo
`expo-iap` 6.7.3 (StoreKit 2; módulo Expo, compatível com o Expo 57 do
projeto; a dependência OpenIAP vem por Swift Package no `pod install`, então o
Mac precisa de rede nesse passo). Para refazer a página da demonstração depois
de mudar a página do celular: `corepack pnpm build:phone-demo` em
`bethstudio-web/frontend` e commit do `src/demo/demoPage.generated.ts`.

**Versão de teste liberada (decisão do Rodrigo, 2026-12-13).** Quem instala
pelo TestFlight (ou roda pelo Xcode) usa tudo sem pagar. A prova é o ambiente
da `AppTransaction` do StoreKit 2 (`getAppTransactionIOS` do `expo-iap`; o
OpenIAP 4.4.1 só devolve a transação cuja assinatura JWS da Apple foi
verificada no aparelho, e a não verificada conta como loja paga):
`Sandbox` ou `Xcode` libera, `Production` segue a assinatura. Nada que o app
ou a página escrevam muda isso (regra em `src/billing/access.ts`,
`isTestEnvironment`/`connectAllowed`). O app mostra "Versão de teste: acesso
liberado" (pt/en) no fim da primeira tela e no menu do app, com o link para a
tela de assinatura, porque o revisor da Apple também roda em sandbox e precisa
ver e testar a compra. Sem módulo nativo novo.

**Teste local da compra:** `storekit/BethStudio.storekit` (produto, preço e
teste grátis de 14 dias, sem nenhum id real). No Xcode: Product → Scheme →
Edit Scheme → Run → Options → StoreKit Configuration. No TestFlight a compra
usa o sandbox da Apple e não cobra.

**Criado na App Store Connect pela API (2026-12-11):**

| Item | Estado |
| --- | --- |
| Grupo de assinatura "Beth Studio" (id 22690712), pt-BR e en-US | criado |
| Assinatura `br.com.mcu.bethstudio.pro.anual` (id 6845881916), nome de referência "Beth Studio Pro semestral", **SIX_MONTHS** (era ONE_YEAR; em 2026-12-12 a API só aceitou mudar a duração depois de apagar as ofertas introdutórias, que foram recriadas), nome "Beth Studio Pro" em pt-BR e en-US, nota de revisão | fica em `MISSING_METADATA` até ter a captura de tela de revisão |
| Preço (2026-12-12): ponto de preço base nos EUA; os outros 174 territórios pela equalização da Apple a partir dele (valores na App Store Connect) | 175 de 175 |
| Disponibilidade da assinatura | 175 territórios, novos territórios ligados |
| Oferta introdutória FREE_TRIAL, TWO_WEEKS | 175 de 175 territórios |
| Preço do app (grátis) e disponibilidade do app | criados (não existiam) |
| Versão iOS "1.0" renomeada para **1.0.0** (id 5a112b3e-59f7-4776-854c-fa25ebfb47c0), copyright "2026 MCU", sem IDFA | feito |
| Ficha pt-BR (principal) e en-US: nome, subtítulo ("Terminais e agentes no celular" / "Terminals and agents on the go"), descrição, palavras-chave, texto promocional, URLs de suporte, marketing e privacidade | feito |
| Categorias Developer Tools / Productivity; direitos de conteúdo (sem conteúdo de terceiros); classificação etária tudo "nenhum" | feito |
| Informações para o revisor (App Review) | **não gravado**: a API exige `contactPhone` |
| App Privacy ("Data Not Collected") | **não existe na API pública** |
| Capturas de tela da versão 1.0.0: iPhone 6.9" (1320×2868, `APP_IPHONE_67`) e iPad 13" (2064×2752, `APP_IPAD_PRO_3GEN_129`), pt-BR e en-US, 5 cada (lista, terminal, bolhas, gravação de voz, primeira tela) | 20 enviadas, todas `COMPLETE` |
| Captura de revisão da assinatura (tela de assinatura) | **não enviada**: tirar no TestFlight com o preço do sandbox |

**Build.** O primeiro build 1.0.0 (29949420) ficou `VALID` e chegou ao grupo
MCU do TestFlight, mas **fecha ao abrir no iOS 27**: compilado com o SDK do
iOS 27, um app sem ciclo de vida por cenas (UIScene) é derrubado pelo UIKit
(visto no simulador iOS 27.2). O plugin `plugins/withSceneLifecycle.js`
(commit f200d4d) liga a cena com o delegado do próprio Expo 57
(`EXExpoAppSceneDelegate`); o build seguinte, **1.0.0 (29949475)**, já tem a correção (conferida
no `Info.plist` do IPA), ficou `VALID` e está no grupo MCU do TestFlight
(`IN_BETA_TESTING`). Use esse build na versão 1.0.0, não o 29949420.

**Capturas.** Geradas no simulador com o app em modo demonstração:
`xcrun simctl launch <udid> br.com.mcu.bethstudio -bethDemoShot list|terminal|chat|voice -bethDemoLang pt|en`
(o link `bethstudio://demo` pede confirmação do sistema e não serve para
automatizar). No iPad a página do celular ocupa uma coluna estreita: as
capturas de iPad mostram isso.

URLs no site (workflow Pages): <https://bethstudio.dev/privacy.html>,
<https://bethstudio.dev/pt/privacidade.html>, <https://bethstudio.dev/support.html>,
<https://bethstudio.dev/pt/suporte.html>. Termos: EULA padrão da Apple.

**Notas para o revisor** (colar em App Review Information → Notes, com o
telefone):

> Beth Studio for iPhone is the mobile companion of Beth Studio, a free
> Windows app (https://bethstudio.dev) that hosts the user's terminals and AI
> coding agents. The phone connects only to the user's own PC, through a
> domain the user configures, so we cannot provide a reviewer account without
> exposing a real computer. On the first screen, tap "Ver demonstração" (See
> demo): it opens a fully local demo with sample terminals (Claude, Codex,
> WSL, PowerShell), the terminal view, the chat-bubble view (speech-bubble
> button at the top of a terminal), a suggestion, sending messages (sample
> replies) and voice recording (the microphone button; the audio is recorded,
> shown as queued and deleted, never sent). Tap "Sair" to leave the demo. The
> Beth Studio Pro 6-month subscription (14-day free trial) gives full access
> to the app; in the App Store version it is needed only to connect to a real
> PC (on the first screen, under "Conectar ao meu PC", "Escanear QR code do
> Beth Studio" or "Entrar" opens the subscription screen). Test builds are
> unlocked: when StoreKit 2's verified AppTransaction reports the Sandbox
> environment (TestFlight, and also App Review) or Xcode, connecting works
> without paying and the app shows a small "Versão de teste: acesso liberado"
> (Test version: full access unlocked) note. So in your review session the
> subscription screen does not appear by itself: open it from the link "Beth
> Studio Pro subscription" ("Assinatura Beth Studio Pro") at the bottom of the
> first screen, or from the same button in the app menu. It offers Subscribe
> (sandbox purchase), Restore Purchases, Terms of Use, Privacy Policy and
> Manage subscription. The demo is always free. The app is shown in Portuguese
> or English according to the device language.

**Passos que só o Rodrigo faz antes de mandar para revisão** (lista
completa e atual no relato de 2026-12-11; ver abaixo):

1. App Store Connect → Business: aceitar o **Paid Applications Agreement** e
   cadastrar dados bancários e fiscais (sem isso a assinatura não é vendida).
2. App Review Information: **telefone** de contato (e colar as notas acima;
   contato Rodrigo Peres Assis, rodrigo@mcu.com.br).
3. Assinatura: enviar a **captura de revisão** (a tela de assinatura, tirada
   no TestFlight) para sair de `MISSING_METADATA`.
4. App Privacy: responder **Data Not Collected** e publicar.
5. Testar no TestFlight a demonstração e a compra sandbox (conta de teste em
   Users and Access → Sandbox), inclusive Restaurar compras.
6. Na versão 1.0.0: escolher o build, conferir as capturas e adicionar a
   assinatura em "In-App Purchases and Subscriptions"; então enviar.

> **Leia primeiro: o que não foi testado** (texto de 2026-10-18; para o iOS, veja o estado acima). Este código foi escrito e validado
> numa máquina Windows, sem Mac, sem aparelho e sem emulador. O que rodou de
> verdade está em [O que foi validado](#o-que-foi-validado). Nenhum build
> Android ou iOS foi gerado e nada foi instalado num celular. Os passos de
> EAS, Intune, Apple Business Manager e TestFlight abaixo seguem a
> documentação dessas ferramentas **como eu a conheço**; as telas e os nomes de
> menu mudam, então confira cada passo na documentação oficial na hora.
> Confirmar também as regras e preços atuais da Apple e do Google.

## 1. O que você (Rodrigo) precisa trocar e fornecer

| Item | Onde | O que fazer |
| --- | --- | --- |
| Identificador iOS | `app.json` -> `expo.ios.bundleIdentifier` (hoje `com.exemplo.bethstudio`) | Trocar pelo identificador da sua empresa (ex. `br.com.suaempresa.bethstudio`). Tem de ser igual ao App ID registrado na Apple. |
| Identificador Android | `app.json` -> `expo.android.package` (hoje `com.exemplo.bethstudio`) | Trocar. **Depois de publicado, não muda mais.** |
| Nome e ícone | `app.json` -> `name`; adicionar `icon` (1024x1024 PNG), `android.adaptiveIcon` e splash | Não há imagens no repositório; sem elas o app usa o ícone padrão do Expo. |
| Conta Expo (EAS) | `npx eas-cli login` e `npx eas-cli init` | `init` grava `extra.eas.projectId` e `owner` no `app.json`. O plano gratuito do EAS tem fila e cota mensal de builds; confira. |
| Conta Apple | EAS pede o login Apple na primeira build iOS | Tem de ser a conta da organização que vai distribuir (veja o item de iOS abaixo). |
| `ascAppId` | `eas.json` -> `submit.ios-store.ios.ascAppId` | ID numérico do app no App Store Connect (só para TestFlight/App Store). |
| Chave de serviço do Google Play | `eas.json` -> `submit.android-aab`, arquivo `play-service-account.json` | Só se for publicar pelo Play (privado). **Nunca** commitar; já está no `.gitignore`. |
| Keystore Android | gerada e guardada pelo EAS | Faça **backup** (`npx eas-cli credentials`). Perder a chave impede atualizar o app instalado (fora do Play App Signing). |
| Certificados/perfis iOS | gerados pelo EAS (ou os seus) | Veja os pré-requisitos por opção. |
| Domínio e senha do celular | **não vão no build** | Cada pessoa digita na primeira abertura. O domínio é o do `bethstudio-proxy` (Configurações -> Celular no Studio). |

Os perfis de `eas.json` não têm segredos. O `.gitignore` bloqueia
`*.jks`, `*.p12`, `*.mobileprovision`, `credentials.json` e
`play-service-account.json`.

## 2. Preparar a máquina

Qualquer sistema serve para **iniciar** os builds, porque eles rodam na
nuvem do EAS (o iOS não precisa de Mac nesse caminho).

```powershell
cd bethstudio-mobile
npm install
npm run verify                  # typecheck + lint + jest (precisa estar verde)
npx expo-doctor                 # 21 verificações
npx eas-cli login
npx eas-cli init                # uma vez; grava o projectId no app.json
```

`appVersionSource` está como `remote` e os perfis de loja têm
`autoIncrement`: o EAS cuida do `buildNumber`/`versionCode`. A versão exibida
(`version` no `app.json`) acompanha a do Beth Studio; mude à mão.

## 3. Android

### 3.1 Gerar

> O caminho usado hoje é o build local no Mac, sem EAS: veja
> [Android no Mac](#android-no-mac-mac12-2026-12-19). Os comandos de EAS abaixo
> ficam como alternativa.

```powershell
# APK: instala direto (sideload, Intune "aplicativo de linha de negócios", link)
npx eas-cli build --platform android --profile android-apk

# AAB: para Google Play (inclusive app privado / Managed Google Play)
npx eas-cli build --platform android --profile android-aab
```

Na primeira vez o EAS oferece **gerar a keystore** (aceite) e a guarda. Faça
`npx eas-cli credentials` -> Android -> baixar um backup.

### 3.2 Distribuir

Opções reais, da mais simples para a mais gerenciada:

1. **Link do EAS (distribuição interna).** O perfil `android-apk` tem
   `distribution: internal`; o fim do build mostra um link/QR. A pessoa abre no
   celular e instala (precisa permitir "instalar apps desconhecidos" para o
   navegador). Sem custo, sem MDM.
2. **Intune (ou outro MDM) com o APK.** Intune -> Apps -> Android -> Adicionar
   -> "Aplicativo de linha de negócios" -> enviar o `.apk`. Atribuir a grupos.
   Funciona em dispositivos gerenciados; o app tem de ter o mesmo `package` e
   ser assinado com a mesma chave a cada versão.
3. **Managed Google Play, aplicativo privado.** Exige conta de desenvolvedor do
   Google Play (taxa única, em geral US$25 - confira) e que a organização use
   Google Workspace/Android Enterprise. Enviar o **AAB**
   (`npx eas-cli submit --platform android --profile android-aab` com a chave de
   serviço, ou pelo console, faixa interna), publicar como app privado e aprovar
   no Managed Google Play. Os aparelhos recebem pela "loja corporativa" e
   atualizam sozinhos. **É a opção que mais se parece com loja corporativa.**
   Não há cobrança por usuário.

Permissões declaradas (`npx expo prebuild --platform android` foi executado e
o manifesto conferido): `RECORD_AUDIO`, `FOREGROUND_SERVICE`,
`FOREGROUND_SERVICE_MICROPHONE`, `MODIFY_AUDIO_SETTINGS`, `POST_NOTIFICATIONS`
(notificação do serviço de gravação), `INTERNET`, `VIBRATE`. Foram bloqueadas
`SYSTEM_ALERT_WINDOW` e `READ/WRITE_EXTERNAL_STORAGE`. Em release o Android
não aceita HTTP em texto puro por padrão (`usesCleartextTraffic` só nas builds
de desenvolvimento).

## 4. iOS

### 4.1 Qual programa da Apple você tem?

O texto abaixo separa o que depende do **tipo** de conta. "Já tenho conta
Apple Developer" costuma ser o **Apple Developer Program** padrão (individual
ou organização). O **Apple Developer Enterprise Program** é outro programa,
com aprovação própria; se não aprovou, é a padrão.

| Opção | Conta | Pré-requisitos | Limites / observações |
| --- | --- | --- | --- |
| **A. TestFlight** | Developer Program padrão | App registrado no App Store Connect (`bundleIdentifier`); build `ios-store`; `ascAppId` | Testadores internos (membros da equipe do App Store Connect, até 100) recebem o build sem revisão da Apple; externos exigem revisão de beta. Cada build expira em 90 dias. Os usuários instalam o app **TestFlight**. Boa para começar. |
| **B. Ad hoc (EAS "internal")** | Developer Program padrão | Registrar o UDID de cada aparelho (`npx eas-cli device:create`); perfil `ios-internal` | Até 100 aparelhos por tipo de dispositivo por ano de assinatura. O perfil vence em 1 ano. Instala por link/QR do EAS ou por MDM. Cada aparelho novo exige regenerar o perfil. |
| **C. App Personalizado (Custom App) no Apple Business Manager** | Developer Program padrão + organização no Apple Business Manager | Organização registrada no ABM (com D-U-N-S); o app enviado ao App Store Connect com distribuição "App personalizado" para o ID da organização; passa pela **revisão da App Review**; MDM integrado ao ABM | É a "loja corporativa" legítima para a conta padrão. Sem limite de aparelhos e sem expirar como TestFlight. Pelo MDM (Intune) entra como app comprado/atribuído. Depende da aprovação da Apple. |
| **D. Enterprise (in-house)** | **Apple Developer Enterprise Program** (conta separada, aprovação da Apple; a Apple pede, entre outros, organização com porte e D-U-N-S) | Certificado de distribuição Enterprise; perfil "in-house"; perfil `ios-enterprise` (`enterpriseProvisioning: universal`) | Sem limite de UDID e sem App Review. A Apple restringe o uso a **funcionários da própria empresa**; uso fora disso põe a conta em risco. Instala por link `itms-services` (HTTPS) ou MDM. Certificados vencem e exigem renovação. |

**Recomendação**: comece com **A (TestFlight)** para validar no aparelho. Para
uso permanente na empresa com a conta que você tem, **C (App Personalizado)**
via Intune; use **B** como ponte. **D** só se a empresa tiver (ou obtiver) o
programa Enterprise.

### 4.2 Gerar

```powershell
# TestFlight / App Personalizado (distribution: store)
npx eas-cli build --platform ios --profile ios-store
npx eas-cli submit --platform ios --profile ios-store   # envia ao App Store Connect

# Ad hoc: registrar aparelhos primeiro
npx eas-cli device:create
npx eas-cli build --platform ios --profile ios-internal

# Enterprise
npx eas-cli build --platform ios --profile ios-enterprise
```

O EAS pede o login Apple e cria certificado e perfil de provisionamento. Se a
conta tem 2FA, vai pedir o código. As credenciais ficam no EAS; para exportar,
`npx eas-cli credentials`.

Confirme o campo `ios.enterpriseProvisioning` de `eas.json` com
`npx eas-cli build:configure` ou na documentação do EAS Build: foi escrito de
memória, a build deve avisar se não existir.

### 4.3 Distribuir pela loja corporativa / MDM (Intune)

- **A.** Convidar os testadores no App Store Connect (TestFlight); eles
  instalam pelo app TestFlight.
- **B / D.** Pelo link do EAS, ou no Intune: Apps -> iOS/iPadOS -> Adicionar ->
  "Aplicativo de linha de negócios" -> enviar o `.ipa` (precisa ser assinado
  com o perfil que cobre o aparelho/organização). Atribuir a grupos.
- **C.** No App Store Connect: pagamentos/preço "gratuito", distribuição
  "App personalizado", informar o ID da organização no ABM. No ABM, aceitar o
  app em "Apps e Livros" e atribuir licenças ao MDM; no Intune, sincronizar o
  token do ABM e atribuir o app.

## 5. Primeira abertura no aparelho (para o usuário)

1. Abrir o app. Digitar o **endereço do servidor** (ex.
   `beth.suaempresa.com.br`) e a **senha do celular**. O app testa o login
   antes de guardar.
2. Tocar no microfone da barra de cima. O sistema pergunta o microfone **uma
   vez**. O app mostra o aviso de privacidade do PC (a mesma confirmação do web
   app) na primeira gravação.
3. Falar, tocar no ✓. O texto entra no campo "Mensagem para o terminal"
   do terminal aberto; confira e toque em Enviar (no web app).
4. Sem rede/PC desligado: o áudio fica na lista (botão de lista com contador)
   e é reenviado sozinho. Falhou 6 vezes: **Tentar de novo / Baixar /
   Descartar**.

## 6. Checklist para testar no aparelho (nada disso foi feito ainda)

Faça num Android e num iPhone, build `android-apk` / TestFlight:

- [ ] Primeira abertura: domínio inválido (`http://`, IP) é recusado; senha
  errada mostra erro; senha certa abre o web app já logado.
- [ ] Microfone: o sistema pergunta uma vez; fechar e abrir o app **não**
  pergunta de novo. Botão de microfone do **web app** não pergunta de novo no
  iOS (`mediaCapturePermissionGrantType="grant"`).
- [ ] Gravar 10 s, parar: texto chega ao campo; a lista fica vazia.
- [ ] Gravar 5 min (duas trocas de trecho): conferir se o texto vem completo e
  **se há falha de áudio na troca de trecho** (risco conhecido).
- [ ] Gravar 30 s e **matar o app** (deslizar para fechar): ao reabrir, o
  trecho aparece na lista e é enviado.
- [ ] Gravar e travar a tela: a gravação continua (iOS: modo de áudio em
  segundo plano; Android: serviço em primeiro plano com notificação). **Risco**:
  não validado; a Apple pode questionar `UIBackgroundModes: audio` numa
  revisão pública (para TestFlight/App Personalizado, justifique como ditado).
- [ ] Desligar o Wi-Fi/dados, gravar, ligar de novo: reenvio imediato
  (`expedite`), contagem regressiva "tentando de novo em N s" na lista.
- [ ] PC desligado/proxy fora: página mostra "Sem conexão com o servidor" e
  recarrega sozinha quando volta.
- [ ] Bloquear 2 min e voltar: terminal reconecta rápido (vigia do web app
  acordado por `online`/`visibilitychange`).
- [ ] Forçar falha (parar o `bethstudio-web` do PC de teste, **nunca o do
  usuário em uso**): 6 tentativas, depois os três botões; **Baixar** abre a
  folha de compartilhamento com o `.m4a`.
- [ ] Texto pronto sem terminal aberto: aviso "Abra um terminal", texto na
  lista; **Colocar no campo** funciona depois.
- [ ] Servidor recusando o formato: se `/api/voice/transcribe` responder 415
  para `audio/mp4`, o `allowedAudio` do Go (`voice.go`) já lista `audio/mp4`; se
  o provedor de voz rejeitar `.m4a` de 16 kHz mono, trocar `sampleRate` em
  `src/voice/service.ts`.
- [ ] Android: o login por cookie. O app lê o `Set-Cookie` do `fetch` do React
  Native e manda o `Cookie` explicitamente. **Se o `Set-Cookie` não vier na
  resposta em algum aparelho/OS**, o envio acusa "O servidor não devolveu a
  sessão"; a alternativa é fazer o envio pelo WebView (ponte `postMessage`).

Chat nativo (ligue **Chat nativo (teste)** no ⋮ da lista; com ele desligado, confira que nada mudou):

- [ ] Abrir um Claude com conversa longa: abre no fim, sem pular. Rolar para cima carrega as anteriores; com o
  agente escrevendo, o texto que está sendo lido não se mexe; **Ir ao fim** volta.
- [ ] Teclado: o campo fica logo acima dele (iPhone com e sem botão, Android com navegação por gestos), cresce
  com o texto e some com o gesto. Enviar com a correção automática pendente não deixa texto no campo.
- [ ] Enviar e voltar logo para a lista; enviar no modo avião (Não enviada, Tentar de novo); enviar, ir para o
  segundo plano e voltar: a mensagem chega uma vez só.
- [ ] Ditar: o texto cai no campo e o áudio sai da lista. Parar a gravação num terminal e abrir outro: o texto
  espera no primeiro. **Com o YouTube tocando**, abrir o app e o chat não para o vídeo.
- [ ] Permissão com comando longo: rola até o fim, Negar e Permitir respondem uma vez; com o cartão aberto, a
  mensagem não vai. Com o teclado aberto, os dois botões continuam à vista.
- [ ] **Parar** interrompe o agente. Terminal comum abre na página; **Abrir na página** e voltar (botão, gesto,
  Voltar do Android) retorna ao chat nativo, e de lá à lista.
- [ ] Temas claro, escuro e um extra; A− e A+; VoiceOver na conversa (a lista é invertida).

## 7. O que foi validado

Rodado em Windows, no diretório `bethstudio-mobile/`:

- `npm run verify`: `tsc --noEmit` limpo, `eslint --max-warnings 0` limpo,
  jest com 9 suítes / 77 testes verdes (lógica pura).
- `npx expo-doctor`: 21 de 21 verificações.
- `npx expo config --type public`: lê o `app.json` e os plugins.
- `npx expo export --platform android --platform ios`: o bundle JS (Hermes) de
  Android e iOS gera sem erro.
- `npx expo prebuild --platform android` (e conferência do
  `AndroidManifest.xml`): permissões e `AudioRecordingService`
  (`foregroundServiceType="microphone"`). O diretório `android/` gerado foi
  apagado (está no `.gitignore`).

Depois (no Mac): o iOS foi compilado e está no TestFlight (2026-12-10) e o
Android foi compilado com Gradle em 2026-12-19 (veja
[Android no Mac](#android-no-mac-mac12-2026-12-19)).

**Não validado** (texto de 2026-10-18): compilação nativa Android (Gradle) e iOS (Xcode; o prebuild
iOS não roda no Windows), execução em emulador ou aparelho, gravação real,
troca de trechos, gravação em segundo plano, upload do arquivo
(`File.upload` do `expo-file-system`), leitura do `Set-Cookie` no React Native,
o `mediaCapturePermissionGrantType` no iOS, o Intune/ABM/TestFlight, a
`enterpriseProvisioning` do EAS. Todos estão no checklist acima.

## 8. Notificações (fase 2)

Não incluídas: o celular bloqueado só recebe aviso por push (APNs/FCM) e isso
exige uma rota nova no `bethstudio-web` para guardar o token e enviar o push
quando um agente termina ou pede permissão. Desenho em
[`ARQUITETURA.md`](ARQUITETURA.md#fase-2-notificações-com-o-celular-bloqueado).
