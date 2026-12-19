// Assinatura de release do Android sem segredo no repositório.
//
// O `expo prebuild` gera o android/app/build.gradle assinando o release com a
// chave de depuração. Este plugin acrescenta a configuração "release", que lê
// a keystore de propriedades do Gradle de fora do repositório (regra "Secrets
// and signing" do AGENTS.md):
//   BETHSTUDIO_UPLOAD_STORE_FILE, BETHSTUDIO_UPLOAD_STORE_PASSWORD,
//   BETHSTUDIO_UPLOAD_KEY_ALIAS, BETHSTUDIO_UPLOAD_KEY_PASSWORD
// Elas vêm de ~/.gradle/gradle.properties ou de variáveis
// ORG_GRADLE_PROJECT_<nome> (é o que scripts/android-release.sh faz, a partir
// de ~/credenciais-android/android-signing.env). Sem BETHSTUDIO_UPLOAD_STORE_FILE
// o release continua assinado com a chave de depuração, como o Expo gera.
// O modelo do Expo 57 chega a este plugin com `signingConfig signingConfigs.debug`
// (sem "="); o arquivo final mostra com "=". Os dois formatos são aceitos.
const { withAppBuildGradle } = require("expo/config-plugins");

const MARK = "BETHSTUDIO_UPLOAD_STORE_FILE";

const RELEASE_CONFIG = `        release {
            if (findProperty('BETHSTUDIO_UPLOAD_STORE_FILE')) {
                storeFile file(findProperty('BETHSTUDIO_UPLOAD_STORE_FILE'))
                storePassword findProperty('BETHSTUDIO_UPLOAD_STORE_PASSWORD')
                keyAlias findProperty('BETHSTUDIO_UPLOAD_KEY_ALIAS')
                keyPassword findProperty('BETHSTUDIO_UPLOAD_KEY_PASSWORD')
            }
        }
`;

const SIGNING_HEAD = /(\n\s*signingConfigs \{\n)/;
const RELEASE_SIGNING =
  /(\n\s*release \{\n(?:\s*\/\/.*\n)*\s*)signingConfig(?: =)? signingConfigs\.debug/;

function patchAppBuildGradle(src) {
  if (src.includes(MARK)) return src;
  if (!SIGNING_HEAD.test(src) || !RELEASE_SIGNING.test(src)) {
    throw new Error(
      "withAndroidReleaseSigning: o android/app/build.gradle gerado mudou; revise o " +
        "plugin (plugins/withAndroidReleaseSigning.js) antes de gerar o release.",
    );
  }
  return src
    .replace(SIGNING_HEAD, `$1${RELEASE_CONFIG}`)
    .replace(
      RELEASE_SIGNING,
      "$1signingConfig = findProperty('BETHSTUDIO_UPLOAD_STORE_FILE') ? signingConfigs.release : signingConfigs.debug",
    );
}

function withAndroidReleaseSigning(config) {
  return withAppBuildGradle(config, (c) => {
    if (c.modResults.language !== "groovy") {
      throw new Error("withAndroidReleaseSigning: só sei ajustar build.gradle em Groovy.");
    }
    c.modResults.contents = patchAppBuildGradle(c.modResults.contents);
    return c;
  });
}

module.exports = withAndroidReleaseSigning;
module.exports.patchAppBuildGradle = patchAppBuildGradle;
