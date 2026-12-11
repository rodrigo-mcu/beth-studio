// O AppDelegate abaixo é o que o `expo prebuild` do Expo 57 gera (trecho).
// eslint-disable-next-line @typescript-eslint/no-require-imports
const { patchAppDelegate, SCENE_MANIFEST } = require("../withSceneLifecycle");

const GENERATED = `internal import Expo
import React

@main
class AppDelegate: ExpoAppDelegate {
  var window: UIWindow?

  var reactNativeDelegate: ExpoReactNativeFactoryDelegate?
  var reactNativeFactory: RCTReactNativeFactory?

  public override func application(
    _ application: UIApplication,
    didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil
  ) -> Bool {
    let delegate = ReactNativeDelegate()
    let factory = ExpoReactNativeFactory(delegate: delegate)
    delegate.dependencyProvider = RCTAppDependencyProvider()

    reactNativeDelegate = delegate
    reactNativeFactory = factory

#if os(iOS) || os(tvOS)
    window = UIWindow(frame: UIScreen.main.bounds)
    factory.startReactNative(
      withModuleName: "main",
      in: window,
      launchOptions: launchOptions)
#endif

    return super.application(application, didFinishLaunchingWithOptions: launchOptions)
  }
}
`;

describe("withSceneLifecycle", () => {
  it("passa a janela para o delegado de cena e expõe a fábrica", () => {
    const out = patchAppDelegate(GENERATED);
    expect(out).toContain("class AppDelegate: ExpoAppDelegate, ExpoReactNativeFactoryProvider {");
    expect(out).not.toContain("UIWindow(frame:");
    expect(out).not.toContain("startReactNative");
    expect(out).toContain("reactNativeFactory = factory");
    expect(patchAppDelegate(out)).toBe(out);
  });

  it("recusa um AppDelegate diferente em vez de compilar algo que cai no iOS 27", () => {
    expect(() => patchAppDelegate("class AppDelegate: Other {}")).toThrow(/AppDelegate/);
  });

  it("declara uma cena com o delegado do Expo", () => {
    const role = SCENE_MANIFEST.UISceneConfigurations.UIWindowSceneSessionRoleApplication[0];
    expect(role.UISceneDelegateClassName).toBe("EXExpoAppSceneDelegate");
    expect(SCENE_MANIFEST.UIApplicationSupportsMultipleScenes).toBe(false);
  });
});
