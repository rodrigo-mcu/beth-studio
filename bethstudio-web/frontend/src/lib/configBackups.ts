// Cópias das configurações (config_backups_api.go).

export interface BackupFile {
  file: string;
  label: string;
  sensitive?: boolean;
  note?: string;
}

export interface BackupVersion {
  id: string;
  file: string;
  at: string;
  size: number;
  summary: string;
  place: "local" | "mirror";
}

export interface ConfigNotice {
  at: string;
  file: string;
  text: string;
}

export interface BackupsView {
  dir: string;
  bytes: number;
  error?: string;
  mirror: { path: string; error?: string; at?: string };
  notices: ConfigNotice[];
  files: BackupFile[];
  versions: BackupVersion[];
}

/** Um Studio antigo não tem esta rota e devolve outra coisa. */
export function isBackupsView(v: unknown): v is BackupsView {
  const o = v as Partial<BackupsView> | null;
  return !!o && Array.isArray(o.files) && Array.isArray(o.versions) && Array.isArray(o.notices);
}

export interface BackupGroup extends BackupFile {
  versions: BackupVersion[];
}

/** Agrupa por arquivo, na ordem da lista do Studio; arquivo sem cópia fica de fora. */
export function groupBackups(v: BackupsView): BackupGroup[] {
  return v.files
    .map((f) => ({ ...f, versions: v.versions.filter((x) => x.file === f.file) }))
    .filter((g) => g.versions.length > 0);
}

export function backupWhen(at: string): string {
  const d = new Date(at);
  if (Number.isNaN(d.getTime())) return "data desconhecida";
  return d.toLocaleString("pt-BR", { day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

/** A pergunta antes de restaurar. A lista de terminais não é trocada: só é oferecida. */
export function restoreQuestion(f: BackupFile, v: BackupVersion): string {
  const what = f.file === "pane-specs.json" ? "Oferecer os terminais da lista" : `Restaurar “${f.label}” como estava`;
  return `${what} em ${backupWhen(v.at)}?`;
}

/** Corpo do pedido: o cofre e os celulares só com a segunda confirmação. */
export function restoreBody(f: BackupFile, v: BackupVersion, sensitiveOk: boolean) {
  return { id: v.id, confirm: true, sensitive_ok: f.sensitive === true && sensitiveOk };
}

export function canRestore(f: BackupFile, sensitiveOk: boolean): boolean {
  return f.sensitive !== true || sensitiveOk;
}
