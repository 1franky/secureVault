import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Events } from "@wailsio/runtime";
import type { CancellablePromise } from "@wailsio/runtime";
import { Service, errorCode, errorText, formatSize } from "./api";
import type { AutoCopy, PathInfo, Progress, Status } from "./api";
import { Button, Context, Icon, Modal } from "./ui";
import type { AppContext, Notice } from "./ui";
import { Cloud } from "./views/Cloud";
import { Decrypt } from "./views/Decrypt";
import { Encrypt } from "./views/Encrypt";
import { Home } from "./views/Home";
import { Keys } from "./views/Keys";
import { Vaults } from "./views/Vaults";

export type View = "home" | "encrypt" | "decrypt" | "vaults" | "cloud" | "keys";

const nav = [
  ["home", "Inicio", "home"],
  ["encrypt", "Cifrar", "lock"],
  ["decrypt", "Descifrar", "unlock"],
  ["vaults", "Mis Vaults", "folder"],
  ["cloud", "Nube", "cloud"],
  ["keys", "Identidades", "key"],
] as const;

interface Operation {
  label: string;
  cancel: () => void;
}

export default function App() {
  const [view, setView] = useState<View>("home");
  const [status, setStatus] = useState<Status | null>(null);
  const [notice, setNotice] = useState<Notice | null>(null);
  const [operation, setOperation] = useState<Operation | null>(null);
  const [progress, setProgress] = useState<Progress | null>(null);
  // Elemento con el que se abre una vista; cambia aunque se elija la misma ruta.
  const [target, setTarget] = useState<{ item: PathInfo; id: number } | null>(null);
  const [autoCopies, setAutoCopies] = useState<AutoCopy[]>([]);
  const busy = useRef(false);

  const refresh = useCallback(async () => {
    try {
      setStatus(await Service.Status());
    } catch (e) {
      setNotice({ kind: "error", text: errorText(e) });
    }
  }, []);

  const run = useCallback(async <T,>(label: string, start: () => CancellablePromise<T>) => {
    if (busy.current) return null;
    busy.current = true;
    setNotice(null);
    setProgress(null);
    try {
      const promise = start();
      setOperation({ label, cancel: () => void promise.cancel() });
      return { value: await promise };
    } catch (e) {
      const canceled = errorCode(e) === "canceled";
      setNotice(canceled ? { kind: "ok", text: "Operación cancelada." } : { kind: "error", text: errorText(e) });
      return null;
    } finally {
      busy.current = false;
      setOperation(null);
    }
  }, []);

  const go = useCallback((next: View, item?: PathInfo) => {
    setNotice(null);
    setTarget((t) => (item ? { item, id: (t?.id ?? 0) + 1 } : null));
    setView(next);
  }, []);

  const openPath = useCallback(
    async (path: string) => {
      try {
        const item = await Service.Inspect(path);
        go(item.kind === "vault" ? "vaults" : item.kind === "encrypted" ? "decrypt" : "encrypt", item);
      } catch (e) {
        setNotice({ kind: "error", text: errorText(e) });
      }
    },
    [go],
  );

  const refreshAutoCopies = useCallback(async () => {
    try {
      setAutoCopies((await Service.AutoCopies()) ?? []);
    } catch (e) {
      setNotice({ kind: "error", text: errorText(e) });
    }
  }, []);

  useEffect(() => void refresh(), [refresh]);
  useEffect(() => void refreshAutoCopies(), [refreshAutoCopies]);
  useEffect(() => Events.On("auto-copy", () => void refreshAutoCopies()), [refreshAutoCopies]);
  useEffect(() => Events.On("progress", (e) => setProgress(e.data)), []);
  useEffect(
    () =>
      Events.On("files-dropped", (e) => {
        const paths = e.data ?? [];
        if (busy.current || document.querySelector("dialog[open]") || paths.length === 0) return;
        // Con un Vault abierto, soltar archivos los añade; véase OpenVault.
        if (document.querySelector("[data-open-vault]")) return;
        if (paths.length > 1) {
          setNotice({ kind: "error", text: "Suelta un solo elemento. Para varios archivos, usa una carpeta o ábrelos en un Vault." });
          return;
        }
        void openPath(paths[0]);
      }),
    [openPath],
  );

  const context = useMemo<AppContext>(
    () => ({ identities: status?.identities ?? [], refresh, notify: setNotice, run }),
    [status, refresh, run],
  );

  if (!status) return <main className="content">{notice && <p role="alert">{notice.text}</p>}</main>;

  const key = target?.id ?? 0;
  const copyProblem = autoCopies.some((c) => c.state === "error" || c.state === "conflict");
  return (
    <Context value={context}>
      <nav className="sidebar" aria-label="Secciones">
        <div className="brand">
          <Icon name="shield" /> SecureVault
        </div>
        {nav.map(([id, label, icon]) => (
          <button key={id} type="button" aria-current={view === id ? "page" : undefined} onClick={() => go(id)}>
            <Icon name={icon} /> {label}
            {id === "cloud" && copyProblem && <span className="badge" role="img" aria-label="Hay copias automáticas sin hacer">!</span>}
          </button>
        ))}
        <span className="version">Versión {status.version}</span>
      </nav>
      <main className="content" data-file-drop-target>
        {notice && (
          <div className={`notice ${notice.kind}`} role={notice.kind === "error" ? "alert" : "status"}>
            <span>{notice.text}</span>
            <Button kind="plain" aria-label="Cerrar aviso" onClick={() => setNotice(null)}>×</Button>
          </div>
        )}
        {view === "home" && <Home status={status} go={go} />}
        {view === "encrypt" && <Encrypt key={key} initial={target?.item} openVault={(item) => go("vaults", item)} />}
        {view === "decrypt" && <Decrypt key={key} initial={target?.item} openVault={(item) => go("vaults", item)} />}
        {view === "vaults" && <Vaults key={key} initial={target?.item} />}
        {view === "cloud" && <Cloud autoCopies={autoCopies} openVaults={() => go("vaults")} />}
        {view === "keys" && <Keys keyringError={status.keyringError} />}
      </main>
      {operation && (
        <Modal title={operation.label} onClose={operation.cancel}>
          <OperationProgress progress={progress} />
          <div className="actions end">
            <Button onClick={operation.cancel}>Cancelar</Button>
          </div>
        </Modal>
      )}
    </Context>
  );
}

function OperationProgress({ progress }: { progress: Progress | null }) {
  if (!progress) return <><progress aria-label="Avance" /><p className="hint">Preparando…</p></>;
  const { done, total } = progress;
  if (!total) return <><progress aria-label="Avance" /><p className="hint">{formatSize(done)} procesados</p></>;
  const percent = Math.min(100, Math.floor((done * 100) / total));
  return (
    <>
      <progress aria-label="Avance" max={100} value={percent} />
      <p className="hint">{percent} % de {formatSize(total)}</p>
    </>
  );
}
