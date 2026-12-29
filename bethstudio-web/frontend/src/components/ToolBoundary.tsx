import { Component, type ReactNode } from "react";
import { SettingsBtn } from "./settings/SettingsUI";

/** Um erro ao desenhar a ferramenta fica nela: sem isto o React apaga a tela inteira do Studio. */
export class ToolBoundary extends Component<{ name: string; onClose: () => void; children: ReactNode }, { failed: boolean }> {
  state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }
  render() {
    if (!this.state.failed) return this.props.children;
    return (
      <div role="alert" className="bt-dialog fixed right-6 top-16 z-[56] flex items-center gap-3 p-3 text-[13px] text-text-1">
        <span>“{this.props.name}” teve um erro. Os terminais continuam.</span>
        <SettingsBtn onClick={this.props.onClose}>Fechar</SettingsBtn>
      </div>
    );
  }
}
