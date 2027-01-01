// Terminal SSH nativo (etapa 0, prova técnica). Veja docs/SSH.md.
//
// O módulo fica fora do app normal (package.json, expo.autolinking.exclude):
// nele, `bethSsh` é null e a tela de desenvolvimento não abre.

import { requireNativeView, requireOptionalNativeModule } from "expo";
import type { ComponentType, Ref } from "react";
import type { ViewProps } from "react-native";

export interface SshState {
  state: "ready" | "closed";
  /** Result.code do núcleo (modules/beth-ssh/go/session.go) */
  code?: number;
  exitStatus?: number;
  detail?: string;
}

export interface SshTerminalRef {
  connect(host: string, port: number, user: string, command: string): Promise<void>;
  disconnect(): Promise<void>;
}

interface BethSshModule {
  readonly devScreen: boolean;
  devPublicKey(): Promise<string>;
  devDeleteKey(): Promise<void>;
}

export const bethSsh = requireOptionalNativeModule<BethSshModule>("BethSsh");

export type SshTerminalProps = ViewProps & {
  ref?: Ref<SshTerminalRef>;
  onState?: (e: { nativeEvent: SshState }) => void;
};

/** A view nativa; null no app normal. */
export const SshTerminal: ComponentType<SshTerminalProps> | null = bethSsh ? requireNativeView<SshTerminalProps>("BethSsh") : null;
