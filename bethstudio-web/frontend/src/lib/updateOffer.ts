// O que a aba Sobre mostra depois de GET /api/update/check.
// A comparação de versão fica no Studio; aqui só decidimos os botões.

export interface UpdateCheck {
  current: string;
  latest?: string;
  update: boolean;
  can_install: boolean;
  ui_available: boolean;
  ui_already: boolean;
  setup_available: boolean;
  message: string;
  html_url?: string;
  api_level?: number;
}

const SITE_PAGE = /^https:\/\/bethstudio\.dev\/(?:[A-Za-z0-9_-][A-Za-z0-9._-]*\/)*(?:[A-Za-z0-9_-][A-Za-z0-9._-]*)?(?:#[A-Za-z0-9._-]+)?$/;
// Um Studio até a 0.8 pode estar com esta interface e ainda manda a página do GitHub.
const OLD_RELEASE_PAGE = /^https:\/\/github\.com\/rodrigo-mcu\/beth-studio\/releases\/tag\/[0-9A-Za-z.+-]+$/;

/** Só a página do site oficial (ou do release antigo). Qualquer outro endereço não vira link. */
export function safeReleaseURL(raw: string | undefined): string | null {
  if (!raw) return null;
  return SITE_PAGE.test(raw) || OLD_RELEASE_PAGE.test(raw) ? raw : null;
}

export interface UpdateButtons {
  showUI: boolean;
  showSetup: boolean;
}

/** allowInstall é falso no modo somente leitura e no Studio aberto pelo navegador. */
export function updateButtons(c: UpdateCheck, allowInstall: boolean): UpdateButtons {
  const can = Boolean(c.update && allowInstall && c.can_install);
  return {
    showUI: can && c.ui_available && !c.ui_already,
    showSetup: can && c.setup_available,
  };
}
