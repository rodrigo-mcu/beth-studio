// Versão do NDK escolhida na hora do build, sem fixar no repositório.
//
// O Expo 57 / React Native 0.86 pedem o NDK 27.1.12297006 e o Gradle tenta
// baixá-lo para dentro do Android SDK quando ele falta. No Mac da MCU o SDK é
// compartilhado (fica no NFS) e já tem o 27.2.12479018; o download automático
// para lá deixou um NDK quebrado (sem source.properties) em 2026-12-19.
// Este plugin põe no android/build.gradle, antes dos plugins do Expo e do
// React Native, um `ext.ndkVersion` lido da propriedade do Gradle
// BETHSTUDIO_NDK_VERSION (scripts/android-release.sh passa a do SDK).
// Sem a propriedade, nada muda: vale o NDK padrão do React Native.
const { withProjectBuildGradle } = require("expo/config-plugins");

const MARK = "BETHSTUDIO_NDK_VERSION";
const ANCHOR = 'apply plugin: "expo-root-project"';
const BLOCK = `// Beth Studio: NDK do SDK local, se informado (plugins/withAndroidNdkVersion.js).
if (findProperty('BETHSTUDIO_NDK_VERSION')) {
  ext.ndkVersion = findProperty('BETHSTUDIO_NDK_VERSION')
}

`;

function patchProjectBuildGradle(src) {
  if (src.includes(MARK)) return src;
  if (!src.includes(ANCHOR)) {
    throw new Error(
      "withAndroidNdkVersion: o android/build.gradle gerado mudou; revise o plugin " +
        "(plugins/withAndroidNdkVersion.js).",
    );
  }
  return src.replace(ANCHOR, BLOCK + ANCHOR);
}

function withAndroidNdkVersion(config) {
  return withProjectBuildGradle(config, (c) => {
    if (c.modResults.language !== "groovy") {
      throw new Error("withAndroidNdkVersion: só sei ajustar build.gradle em Groovy.");
    }
    c.modResults.contents = patchProjectBuildGradle(c.modResults.contents);
    return c;
  });
}

module.exports = withAndroidNdkVersion;
module.exports.patchProjectBuildGradle = patchProjectBuildGradle;
