# bethstudio-mobile

App Android/iOS (Expo + TypeScript) do celular do Beth Studio. É uma **casca
fina**: abre o web app do celular (`bethstudio-web/frontend/src/phone/`) do
seu próprio domínio dentro de um WebView e acrescenta o que o navegador não
resolve:

- microfone com permissão pedida **uma vez**;
- gravação **direto em arquivo** no aparelho (em trechos fechados), com fila
  persistente de envio e nova tentativa (2, 4, 8, 15, 30 s; 6 tentativas) e
  os botões **Tentar de novo / Baixar / Descartar**;
- reconexão rápida ao voltar para o app e quando a rede volta;
- domínio e senha do celular guardados no cofre do aparelho.

Notificações com o celular bloqueado ficaram para a fase 2 (precisam de um
envio de push no PC). Há também telas nativas (lista de terminais) e, desligados
por padrão, o chat nativo e a conversa com IA. O desenho completo:
[`docs/ARQUITETURA.md`](docs/ARQUITETURA.md). O que conferir num aparelho:
[`docs/CHECKLIST.md`](docs/CHECKLIST.md).

> `docs/REMOTE_ACCESS.md` é uma proposta antiga (Tailscale) e **não** é o que
> roda.

## Licença e preço

O código é aberto, licença MIT ([`LICENSE`](LICENSE)). O app **pronto da loja** é
pago, por assinatura: é o que paga a manutenção. Quem quiser compila o seu, sem
pagar. E a página web do celular, no navegador, é gratuita.

## Compile o seu

Você precisa do [Node.js](https://nodejs.org) 22.18 ou mais novo (o CI usa o 24) e
de um Beth Studio com o acesso pelo celular configurado. Na pasta
`bethstudio-mobile/`:

1. `npm ci`
2. Crie o arquivo `.env.local` com esta linha. Ela tira a tela de assinatura:

   ```
   EXPO_PUBLIC_BETHSTUDIO_SELF_BUILD=1
   ```

3. No `app.json`, troque `ios.bundleIdentifier` e `android.package`
   (`br.com.mcu.bethstudio`) por um identificador seu, como
   `com.seunome.bethstudio`. O original pertence à MCU: a Apple não deixa outra
   conta assinar com ele, e no Android ele entraria em conflito com o app da loja.

**iPhone** (precisa de um Mac com o Xcode e o CocoaPods):

```sh
npx expo prebuild -p ios
npx expo run:ios --device --configuration Release
```

Se a assinatura falhar, abra o `.xcworkspace` da pasta `ios/` no Xcode e escolha a
sua conta em *Signing & Capabilities*. Com a conta Apple gratuita o app instalado
vale 7 dias e depois precisa ser instalado de novo; com a conta paga de
desenvolvedor, um ano.

**Android** (Android Studio ou o SDK, com o JDK 17):

```sh
npx expo prebuild -p android
npx expo run:android --variant release
```

O APK fica em `android/app/build/outputs/apk/release/`. Sem uma chave sua, ele sai
assinado com a chave de depuração: serve para o seu aparelho, não para publicar.

**O que muda na compilação própria**

- **Assinatura:** com a opção do passo 2, o app conecta livre e não fala com a App
  Store. Sem ela, no iPhone, o app pede a assinatura Beth Studio Pro, que só existe
  para o app da loja, e você ficaria parado nessa tela (pelo Xcode o app costuma se
  reconhecer como versão de teste, mas não conte com isso). No Android não há
  assinatura no código de hoje.
- **Não há** atualização automática: para atualizar, baixe o código novo e compile
  de novo. Uma assinatura feita na loja não passa para o seu app, nem precisa.
- **Denúncia de resposta da IA** (conversa com IA, em teste): não é enviada a
  ninguém, porque o destino (`extra.iaReportUrl`) vem vazio.
- Todo o resto usa só o seu PC e funciona igual.

Não publique o seu app com o nome e o ícone do Beth Studio como se fosse o oficial.

## Como funciona

1. Primeira abertura: pede o endereço do servidor (o domínio do
   `bethstudio-proxy`) e a senha do celular, testa o login e guarda tudo no
   `expo-secure-store`. Só HTTPS.
2. Depois abre `https://<domínio>/` no WebView e entra sozinho.
3. Barra nativa no topo: botão de microfone (grava/para), lista de áudios e
   textos (com contador) e o aviso passageiro.
4. O texto transcrito é colocado no campo "Mensagem para o terminal" do web
   app; o envio ao terminal continua sendo o **Enviar** de lá.

## Rodar

O app usa módulos nativos (`expo-audio`, `expo-secure-store`,
`react-native-webview`). Para testar de verdade (permissões do `app.json`,
gravação em segundo plano) use uma build de desenvolvimento
(`npx expo run:android` com o Android SDK, ou uma build do EAS), não o Expo Go;
no Expo Go, nada disso foi tentado.

```powershell
npm install
npm run verify              # typecheck + lint + jest
npx expo start              # com uma development build instalada
```

## Verificar

```powershell
npm run typecheck   # tsc --noEmit
npm run lint        # eslint (eslint-config-expo), sem avisos
npm test            # jest: lógica pura
npx expo-doctor
```

## Estrutura

```
app/index.tsx            Setup (primeira vez) ou Shell
src/ui/                  Setup, Shell (WebView + barra), TakesPanel, tema
src/storage/secrets.ts   domínio e senha no cofre
src/config/domain.ts     validação do domínio (só HTTPS)
src/voice/
  retry.ts               política 2/4/8/15/30 s, 6 tentativas, ApiError
  queue.ts               estados da fila, recuperação, persistência (puro)
  sender.ts              envia uma gravação trecho a trecho (puro)
  segmented.ts           gravação em trechos de 2 min (gravador injetado)
  recordedFile.ts        escolha do arquivo gravado, silêncio, medidor
  api.ts                 login por cookie, /api/voice/*, 401 -> entra de novo
  http.ts                fetch e File.upload de verdade
  describe.ts            texto e botões de cada cartão da lista
  service.ts             liga tudo ao aparelho (permissão, disco, timers)
src/web/inject.ts        scripts injetados no web app, navegação permitida
eas.json                 perfis de build (APK, AAB, iOS interno, enterprise, loja)
docs/                    ARQUITETURA, CHECKLIST, SSH (prova técnica), REMOTE_ACCESS (antigo)
```
