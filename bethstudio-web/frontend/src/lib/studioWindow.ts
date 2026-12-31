// O que as janelas próprias do Studio (Configurações, Estatísticas do Router) têm em comum.
import { useEffect, useLayoutEffect, useMemo, useState } from "react";
import type { useCatalog } from "./appearance";
import type { SettingsEvent } from "./types";
import { setOriginalStyle } from "./uiStyle";
import { applyUI, knownUIColors, type UIColors } from "./uiTheme";

/**
 * O conteúdo só aparece com o tema e o estilo salvos já aplicados: mostrado antes, ele trocava de
 * cor e de estilo na frente do usuário (a janela piscava ao abrir). Sem resposta, aparece assim mesmo.
 */
export function useStudioLook(settings: SettingsEvent | null, catalog: ReturnType<typeof useCatalog>, preview: UIColors | null): boolean {
  const colors = useMemo(() => knownUIColors(settings, catalog.themes && catalog.themeById), [settings, catalog]);
  const [late, setLate] = useState(false);
  const [shown, setShown] = useState(false);
  useEffect(() => {
    const t = window.setTimeout(() => setLate(true), 1500);
    return () => window.clearTimeout(t);
  }, []);
  const look = settings?.sidebar?.look;
  useLayoutEffect(() => {
    const c = preview ?? colors;
    if (c) applyUI(c);
    if (!c && !late) return;
    setOriginalStyle(look !== "card");
    setShown(true);
  }, [preview, colors, look, late]);
  return shown;
}

/** Soltar um arquivo na janela não pode navegá-la para ele. */
export function useNoFileDrop() {
  useEffect(() => {
    const block = (e: DragEvent) => {
      if (e.dataTransfer?.types.includes("Files")) e.preventDefault();
    };
    window.addEventListener("dragover", block);
    window.addEventListener("drop", block);
    return () => {
      window.removeEventListener("dragover", block);
      window.removeEventListener("drop", block);
    };
  }, []);
}
