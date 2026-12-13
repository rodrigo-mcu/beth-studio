import type { PaneInfo } from "./types";

export interface TabGroup {
  tabId: number;
  label: string;
  panes: PaneInfo[];
}

export interface WindowGroup {
  windowId: number;
  label: string;
  tabs: TabGroup[];
}

/** Agrupa os panes por janela e aba (ordem estavel por id). */
export function groupPanes(panes: PaneInfo[]): WindowGroup[] {
  const wins = new Map<number, Map<number, PaneInfo[]>>();
  for (const p of panes) {
    let tabs = wins.get(p.window_id);
    if (!tabs) {
      tabs = new Map();
      wins.set(p.window_id, tabs);
    }
    let list = tabs.get(p.tab_id);
    if (!list) {
      list = [];
      tabs.set(p.tab_id, list);
    }
    list.push(p);
  }
  const winIds = [...wins.keys()].sort((a, b) => a - b);
  return winIds.map((wid, wi) => {
    const tabs = wins.get(wid)!;
    const tabIds = [...tabs.keys()].sort((a, b) => a - b);
    const first = tabs.get(tabIds[0])![0];
    return {
      windowId: wid,
      label: first.window_title?.trim() || `Janela ${wi + 1}`,
      tabs: tabIds.map((tid, ti) => {
        const ps = tabs.get(tid)!.sort((a, b) => a.pane_id - b.pane_id);
        return {
          tabId: tid,
          label: ps[0].tab_title?.trim() || `Aba ${ti + 1}`,
          panes: ps,
        };
      }),
    };
  });
}

// shortCwd, cwdPath, isShellExeTitle e paneLabel ficam em src/shared (o app nativo usa o mesmo código).
export { cwdPath, isShellExeTitle, paneLabel, shortCwd } from "../shared/paneText.ts";
