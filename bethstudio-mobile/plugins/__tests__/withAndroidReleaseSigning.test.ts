// O build.gradle abaixo é o trecho que o `expo prebuild` do Expo 57 gera.
// eslint-disable-next-line @typescript-eslint/no-require-imports
const { patchAppBuildGradle } = require("../withAndroidReleaseSigning");

const GENERATED = `android {
    signingConfigs {
        debug {
            storeFile file('debug.keystore')
            storePassword 'android'
            keyAlias 'androiddebugkey'
            keyPassword 'android'
        }
    }
    buildTypes {
        debug {
            signingConfig = signingConfigs.debug
        }
        release {
            // Caution! In production, you need to generate your own keystore file.
            // see https://reactnative.dev/docs/signed-apk-android.
            signingConfig = signingConfigs.debug
            minifyEnabled enableMinifyInReleaseBuilds
        }
    }
}
`;

describe("withAndroidReleaseSigning", () => {
  it("assina o release com a keystore das propriedades do Gradle", () => {
    const out = patchAppBuildGradle(GENERATED);
    expect(out).toContain("        release {\n            if (findProperty('BETHSTUDIO_UPLOAD_STORE_FILE')) {");
    expect(out).toContain(
      "signingConfig = findProperty('BETHSTUDIO_UPLOAD_STORE_FILE') ? signingConfigs.release : signingConfigs.debug",
    );
    // O debug continua com a chave de depuração.
    expect(out).toContain("        debug {\n            signingConfig = signingConfigs.debug\n        }");
    // Nenhum segredo no arquivo gerado: só nomes de propriedades.
    expect(out).not.toMatch(/storePassword '(?!android')/);
  });

  it("aceita o modelo sem \"=\" (como chega ao plugin no prebuild)", () => {
    const old = GENERATED.replace(/signingConfig = /g, "signingConfig ");
    const out = patchAppBuildGradle(old);
    expect(out).toContain(
      "signingConfig = findProperty('BETHSTUDIO_UPLOAD_STORE_FILE') ? signingConfigs.release : signingConfigs.debug",
    );
    expect(out).toContain("        debug {\n            signingConfig signingConfigs.debug\n        }");
  });

  it("é idempotente", () => {
    const once = patchAppBuildGradle(GENERATED);
    expect(patchAppBuildGradle(once)).toBe(once);
  });

  it("falha se o build.gradle gerado mudar", () => {
    expect(() => patchAppBuildGradle("android {}\n")).toThrow(/withAndroidReleaseSigning/);
  });
});
