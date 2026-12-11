// Ciclo de vida por cenas (UIScene) no iOS.
//
// Compilado com o SDK do iOS 27, um app sem UIApplicationSceneManifest é
// derrubado pelo próprio UIKit ao abrir
// (_UIApplicationEvaluateRuntimeIssueForNoSceneLifecycleAdoption, EXC_BREAKPOINT).
// O Expo 57 já traz o delegado de cena (ExpoAppSceneDelegate, nome Objective-C
// EXExpoAppSceneDelegate), mas o AppDelegate que o `expo prebuild` gera ainda
// cria a janela sozinho. Este plugin:
//   1. declara a cena no Info.plist apontando para EXExpoAppSceneDelegate;
//   2. faz o AppDelegate expor a fábrica do React Native
//      (ExpoReactNativeFactoryProvider) e deixa a janela para o delegado de cena.
// Links (bethstudio://) continuam chegando: o delegado de cena repassa ao AppDelegate.
const { withAppDelegate, withInfoPlist } = require("expo/config-plugins");

const SCENE_MANIFEST = {
  UIApplicationSupportsMultipleScenes: false,
  UISceneConfigurations: {
    UIWindowSceneSessionRoleApplication: [
      {
        UISceneConfigurationName: "Default Configuration",
        UISceneDelegateClassName: "EXExpoAppSceneDelegate",
      },
    ],
  },
};

const WINDOW_BLOCK =
  /\n#if os\(iOS\) \|\| os\(tvOS\)\n\s*window = UIWindow\(frame: UIScreen\.main\.bounds\)\n\s*factory\.startReactNative\([\s\S]*?\)\n#endif\n/;

function patchAppDelegate(src) {
  if (src.includes("ExpoReactNativeFactoryProvider")) return src;
  const head = "class AppDelegate: ExpoAppDelegate {";
  if (!src.includes(head) || !WINDOW_BLOCK.test(src)) {
    throw new Error(
      "withSceneLifecycle: o AppDelegate.swift gerado mudou; revise o plugin " +
        "(plugins/withSceneLifecycle.js) antes de compilar para o iOS 27.",
    );
  }
  return src
    .replace(head, "class AppDelegate: ExpoAppDelegate, ExpoReactNativeFactoryProvider {")
    .replace(
      WINDOW_BLOCK,
      "\n    // A janela e o React Native começam no delegado de cena (EXExpoAppSceneDelegate).\n",
    );
}

function withSceneLifecycle(config) {
  config = withInfoPlist(config, (c) => {
    c.modResults.UIApplicationSceneManifest = SCENE_MANIFEST;
    return c;
  });
  return withAppDelegate(config, (c) => {
    if (c.modResults.language !== "swift") {
      throw new Error("withSceneLifecycle: só sei ajustar AppDelegate em Swift.");
    }
    c.modResults.contents = patchAppDelegate(c.modResults.contents);
    return c;
  });
}

module.exports = withSceneLifecycle;
module.exports.patchAppDelegate = patchAppDelegate;
module.exports.SCENE_MANIFEST = SCENE_MANIFEST;
