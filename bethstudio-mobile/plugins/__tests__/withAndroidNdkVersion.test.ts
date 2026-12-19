// O android/build.gradle abaixo é o fim do que o `expo prebuild` do Expo 57 gera.
// eslint-disable-next-line @typescript-eslint/no-require-imports
const { patchProjectBuildGradle } = require("../withAndroidNdkVersion");

const GENERATED = `allprojects {
  repositories {
    google()
    mavenCentral()
  }
}

apply plugin: "expo-root-project"
apply plugin: "com.facebook.react.rootproject"
`;

describe("withAndroidNdkVersion", () => {
  it("define o ndkVersion pela propriedade antes dos plugins do Expo e do React Native", () => {
    const out = patchProjectBuildGradle(GENERATED);
    const block = out.indexOf("ext.ndkVersion = findProperty('BETHSTUDIO_NDK_VERSION')");
    expect(block).toBeGreaterThan(0);
    expect(block).toBeLessThan(out.indexOf('apply plugin: "expo-root-project"'));
  });

  it("é idempotente", () => {
    const once = patchProjectBuildGradle(GENERATED);
    expect(patchProjectBuildGradle(once)).toBe(once);
  });

  it("falha se o build.gradle gerado mudar", () => {
    expect(() => patchProjectBuildGradle("allprojects {}\n")).toThrow(/withAndroidNdkVersion/);
  });
});
