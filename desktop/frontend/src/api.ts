import { Dialogs } from "@wailsio/runtime";
import { Service } from "../bindings/github.com/1franky/secureVault/adapters/desktop";
import type { VaultInfo } from "../bindings/github.com/1franky/secureVault/adapters/desktop";

export { Service };
export type {
  AutoCopy, CloudFolders, CloudStatus, CloudVault, Credential, Identity, PathInfo, Progress, Status, VaultContents, VaultInfo,
} from "../bindings/github.com/1franky/secureVault/adapters/desktop";

export type Mode = "identity" | "password" | "both";
/** El modo llega como texto desde Go; está vacío si el Vault no se encuentra. */
export const modeOf = (v: { mode: VaultInfo["mode"] }) => String(v.mode) as Mode | "";
export const goMode = (mode: Mode) => mode as unknown as VaultInfo["mode"];

export const MIN_PASSWORD = 12;

const messages: Record<string, string> = {
  empty_password: "Escribe una contraseña.",
  weak_password: `La contraseña debe tener al menos ${MIN_PASSWORD} caracteres.`,
  invalid_credential: "La identidad o la contraseña no abre estos datos.",
  credential_mismatch: "Estos datos no se abren con esa credencial.",
  key_not_found: "Esa identidad no está guardada en este equipo.",
  corrupted: "Los datos están dañados o no son de SecureVault.",
  unsupported_version: "Este Vault se creó con una versión más reciente de SecureVault.",
  destination_exists: "El destino ya existe. Elige otro nombre; nunca se sobrescribe.",
  entry_exists: "El Vault ya contiene un elemento con ese nombre.",
  key_exists: "Ya existe una identidad con ese nombre.",
  vault_busy: "Otro programa está usando este Vault.",
  not_vault: "Esa carpeta no es un Vault.",
  cloud_client: "Hace falta un archivo de credenciales de Google de tipo «App de escritorio».",
  cloud_login: "No hay una sesión válida en Google Drive. Inicia sesión de nuevo.",
  cloud_not_found: "Esa copia ya no está completa en la nube.",
  cloud_full: "No queda espacio en Google Drive.",
  cloud_unavailable: "No se pudo conectar con Google Drive. Revisa la conexión y vuelve a intentarlo.",
  copy_incomplete: "La copia está incompleta. Puede que aún se esté sincronizando: espera y vuelve a intentarlo.",
  copy_conflict: "La copia cambió desde otro sitio, o ya había otra con ese nombre. No se ha modificado.",
  not_found: "No se encontró el archivo o la carpeta.",
};

/** Error que devuelve MarshalError en Go; Wails lo entrega en cause. */
const serviceError = (e: unknown) => (e as { cause?: { code?: string; message?: string } } | null)?.cause;

export function errorCode(e: unknown): string {
  if (e instanceof Error && e.name === "CancelError") return "canceled";
  return serviceError(e)?.code ?? "error";
}

export function errorText(e: unknown): string {
  const known = messages[errorCode(e)];
  if (known) return known;
  return serviceError(e)?.message ?? (e instanceof Error ? e.message : String(e));
}

export function formatSize(n: number): string {
  if (n < 1024) return `${n} B`;
  const units = ["KiB", "MiB", "GiB", "TiB"];
  let i = -1;
  do {
    n /= 1024;
    i++;
  } while (n >= 1024 && i < units.length - 1);
  return `${n.toFixed(1)} ${units[i]}`;
}

export const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

export const baseName = (path: string) => path.split(/[\\/]/).filter(Boolean).pop() ?? path;

/** Los diálogos devuelven "" al cancelar; algunos sistemas lo comunican como error. */
async function choose(dialog: Promise<string>): Promise<string> {
  try {
    return (await dialog) || "";
  } catch {
    return "";
  }
}

export const pickFile = (title: string) => choose(Dialogs.OpenFile({ Title: title, CanChooseFiles: true }));

export const pickFolder = (title: string) =>
  choose(Dialogs.OpenFile({ Title: title, CanChooseDirectories: true, CanChooseFiles: false }));

export function pickDestination(title: string, suggested: string): Promise<string> {
  const name = baseName(suggested);
  const directory = suggested.slice(0, suggested.length - name.length);
  return choose(
    Dialogs.SaveFile({ Title: title, Filename: name, CanCreateDirectories: true, ...(directory ? { Directory: directory } : {}) }),
  );
}
