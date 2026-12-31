import { useCallback, useEffect, useState } from "react";
import type { ReactNode } from "react";
import { Service, errorCode, errorText, formatSize, modeOf, pickDestination, pickFile, pickFolder } from "../api";
import type { AutoCopy, CloudFolders, CloudStatus, CloudVault, VaultInfo } from "../api";
import { Button, Confirm, Header, Icon, Modal, useApp } from "../ui";

export function Cloud({ autoCopies, openVaults }: { autoCopies: AutoCopy[]; openVaults: () => void }) {
  const { notify } = useApp();
  const [status, setStatus] = useState<CloudStatus | null>(null);
  const [folders, setFolders] = useState<CloudFolders | null>(null);
  const [inFolder, setInFolder] = useState<boolean | null>(null);

  const load = useCallback(async () => {
    try {
      const f = await Service.CloudFolders();
      setFolders(f);
      const s = await Service.CloudStatus();
      setStatus(s);
      // Se empieza por lo que ya esté configurado.
      setInFolder((current) => current ?? (f.selected !== "" && !s.loggedIn));
    } catch (e) {
      setInFolder((current) => current ?? true);
      notify({ kind: "error", text: errorText(e) });
    }
  }, [notify]);
  useEffect(() => void load(), [load]);

  if (inFolder === null || !folders) return <Header title="Nube" />;
  const tabs = (
    <div className="segmented" role="radiogroup" aria-label="Dónde guardar las copias">
      <button type="button" role="radio" aria-checked={!inFolder} onClick={() => setInFolder(false)}>Google Drive</button>
      <button type="button" role="radio" aria-checked={inFolder} onClick={() => setInFolder(true)}>iCloud, Proton u otra carpeta</button>
    </div>
  );
  const source = { tabs, reload: load, openVaults, updated: autoCopies.map((c) => c.time).join() };
  const ready = inFolder ? folders.selected !== "" : !!status?.loggedIn;
  return (
    <>
      {inFolder ? <Folder folders={folders} {...source} /> : <Drive status={status} {...source} />}
      <AutoCopies list={autoCopies} destination={ready ? (inFolder ? folders.selected : "") : null} />
    </>
  );
}

/** Copias automáticas de todos los destinos. destination es donde se crean las nuevas, o null. */
function AutoCopies({ list, destination }: { list: AutoCopy[]; destination: string | null }) {
  const { notify, run } = useApp();
  const [choosing, setChoosing] = useState(false);
  const [replacing, setReplacing] = useState<AutoCopy | null>(null);

  const attempt = async (action: () => Promise<unknown>) => {
    try {
      await action();
    } catch (e) {
      notify({ kind: "error", text: errorText(e) });
    }
  };
  const detail = (c: AutoCopy) => {
    switch (c.state) {
      case "ok": return c.time ? `Al día. Última copia: ${new Date(c.time).toLocaleString("es")}` : "Al día.";
      case "copying": return "Copiando…";
      case "conflict": return errorText({ cause: { code: "copy_conflict" } });
      case "error": return `${errorText({ cause: c })} Se volverá a intentar en unos minutos.`;
      default: return "Pendiente de copiar.";
    }
  };
  if (destination === null && list.length === 0) return null;
  return (
    <>
      <div className="section">
        <h2>Copia automática</h2>
        <div className="actions">
          {list.some((c) => c.state === "error" || c.state === "conflict") && (
            <Button onClick={() => attempt(() => Service.RetryAutoCopies())}>Reintentar</Button>
          )}
          {destination !== null && <Button onClick={() => setChoosing(true)}>Activar para un Vault</Button>}
        </div>
      </div>
      <p className="hint">
        Mientras SecureVault está abierto, los cambios del Vault se copian solos, también lo que quites de él.
      </p>
      <ul className="list">
        {list.map((c) => (
          <li key={`${c.folder}|${c.vault}`}>
            <Icon name="cloud" />
            <div className="grow">
              <strong title={c.vault}>{c.name}</strong>
              <span className="hint path">{c.folder || "Google Drive"}</span>
              <span className={c.state === "error" || c.state === "conflict" ? "hint error-text" : "hint"}>{detail(c)}</span>
            </div>
            {c.state === "conflict" && <Button onClick={() => setReplacing(c)}>Reemplazar copia</Button>}
            <Button aria-label={`Desactivar la copia automática de ${c.name}`} onClick={() => attempt(() => Service.SetAutoCopy(c.vault, c.folder, false))}>
              Desactivar
            </Button>
          </li>
        ))}
      </ul>
      {choosing && destination !== null && (
        <ChooseVault
          title="Activar la copia automática"
          action="Activar"
          onClose={() => setChoosing(false)}
          onChoose={(path) => {
            setChoosing(false);
            void attempt(() => Service.SetAutoCopy(path, destination, true));
          }}
        />
      )}
      {replacing && (
        <Confirm
          title="La copia tiene cambios que no están en este Vault"
          action="Reemplazar"
          onClose={() => setReplacing(null)}
          onConfirm={() => {
            const { folder, vault } = replacing;
            setReplacing(null);
            void run("Guardando copia…", () => Service.CloudUpload(folder, vault, true));
          }}
        >
          Quedará igual que el Vault de este equipo y se perderá lo que solo esté en ella. Si no sabes qué contiene,
          cancela y usa «Recuperar» para guardarla aparte.
        </Confirm>
      )}
    </>
  );
}

interface SourceProps {
  tabs: ReactNode;
  reload: () => Promise<void>;
  openVaults: () => void;
  /** Cambia cuando termina una copia automática. */
  updated: string;
}

function Drive({ status, tabs, reload, openVaults, updated }: SourceProps & { status: CloudStatus | null }) {
  const { notify, run } = useApp();
  const login = async (client: string) => {
    if (await run("Continúa en el navegador…", () => Service.CloudLogin(client))) await reload();
  };
  const logout = async () => {
    try {
      await Service.CloudLogout();
      await reload();
    } catch (e) {
      notify({ kind: "error", text: errorText(e) });
    }
  };
  const importClient = async () => {
    const path = await pickFile("Elige el archivo de credenciales de Google");
    if (path) await login(path);
  };

  if (status?.loggedIn) {
    return (
      <Copies
        folder=""
        subtitle={`Google Drive, ${status.email}`}
        action={<Button onClick={logout}>Cerrar sesión</Button>}
        tabs={tabs}
        openVaults={openVaults}
        updated={updated}
      />
    );
  }
  return (
    <>
      <Header title="Nube">Guarda copias de tus Vaults. Todo se cifra antes de salir de este equipo.</Header>
      {tabs}
      <section className="dropzone">
        <Icon name="cloud" />
        {status?.configured ? (
          <>
            <span>Se abrirá tu navegador para iniciar sesión.</span>
            <div className="actions">
              <Button kind="primary" onClick={() => login("")}>Conectar con Google Drive</Button>
              <Button onClick={importClient}>Usar otras credenciales</Button>
            </div>
          </>
        ) : (
          <>
            <span>La primera vez necesitas un archivo de credenciales de Google. Los pasos están en docs/nube.md.</span>
            <Button kind="primary" onClick={importClient}>Elegir archivo de credenciales</Button>
          </>
        )}
      </section>
      <p className="hint">SecureVault solo puede ver los archivos que él mismo guarda en tu Drive.</p>
    </>
  );
}

function Folder({ folders, tabs, reload, openVaults, updated }: SourceProps & { folders: CloudFolders }) {
  const { notify } = useApp();
  const [changing, setChanging] = useState(false);
  const select = async (path: string) => {
    if (!path) return;
    try {
      await Service.SetCloudFolder(path);
      await reload();
      setChanging(false);
    } catch (e) {
      notify({ kind: "error", text: errorText(e) });
    }
  };

  if (folders.selected && !changing) {
    return (
      <Copies
        key={folders.selected}
        folder={folders.selected}
        subtitle={folders.selected}
        action={<Button onClick={() => setChanging(true)}>Cambiar carpeta</Button>}
        tabs={tabs}
        openVaults={openVaults}
        updated={updated}
      />
    );
  }
  return (
    <>
      <Header title="Nube">Guarda copias de tus Vaults. Todo se cifra antes de salir de este equipo.</Header>
      {tabs}
      <section className="dropzone">
        <Icon name="cloud" />
        <span>Elige una carpeta que ya se sincronice en este equipo. La aplicación de ese servicio se encarga de subirla.</span>
        <div className="actions">
          {(folders.places ?? []).map((p) => (
            <Button key={p.path} kind="primary" title={p.path} onClick={() => select(p.path)}>Usar {p.name}</Button>
          ))}
          <Button onClick={async () => select(await pickFolder("Elige la carpeta para las copias"))}>Elegir otra carpeta</Button>
          {changing && <Button onClick={() => setChanging(false)}>Cancelar</Button>}
        </div>
      </section>
      <p className="hint">Cambiar de carpeta no mueve ni elimina las copias que ya tengas.</p>
    </>
  );
}

/** Copias guardadas en folder, o en Google Drive si está vacío. */
function Copies({ folder, subtitle, action, tabs, openVaults, updated }: {
  folder: string;
  subtitle: string;
  action: ReactNode;
  tabs: ReactNode;
  openVaults: () => void;
  updated: string;
}) {
  const { notify, run } = useApp();
  const [copies, setCopies] = useState<CloudVault[] | null>(null);
  const [choosing, setChoosing] = useState(false);
  const [replacing, setReplacing] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      setCopies((await Service.CloudVaults(folder)) ?? []);
    } catch (e) {
      setCopies([]);
      notify({ kind: "error", text: errorText(e) });
    }
  }, [folder, notify]);
  useEffect(() => void load(), [load, updated]);

  const upload = async (path: string, replace = false) => {
    setChoosing(false);
    let exists = false;
    let kept = "";
    const done = await run(folder ? "Guardando copia…" : "Subiendo a Google Drive…", () => {
      const call = Service.CloudUpload(folder, path, replace);
      call.then((name) => { kept = name; }, (e) => { exists = errorCode(e) === "destination_exists"; });
      return call;
    });
    if (done) {
      let text = folder ? "Copia guardada en la carpeta. El servicio la subirá cuando sincronice." : "Copia guardada en Google Drive.";
      if (kept) text += ` La que había puede ser de otro Vault o tener otra contraseña, así que se conserva como «${kept}».`;
      notify({ kind: "ok", text });
    }
    if (exists && !replace) {
      notify(null);
      setReplacing(path);
    }
    await load();
  };
  const download = async (name: string) => {
    const output = await pickDestination("Guardar Vault como", name);
    if (output && (await run("Recuperando la copia…", () => Service.CloudDownload(folder, name, output)))) {
      notify({ kind: "ok", text: "Vault recuperado. Ábrelo en «Mis Vaults» y verifícalo antes de borrar otras copias." });
      openVaults();
    }
  };

  const detail = (c: CloudVault) => {
    if (c.complete) return `${new Date(c.created).toLocaleString("es")}, ${formatSize(c.bytes)}`;
    return folder
      ? "Incompleta, o todavía se está sincronizando."
      : "Subida interrumpida. Vuelve a subir el Vault para completarla.";
  };
  return (
    <>
      <Header
        title="Nube"
        actions={
          <>
            {action}
            <Button kind="primary" onClick={() => setChoosing(true)}><Icon name="plus" /> Guardar copia</Button>
          </>
        }
      >
        {subtitle}
      </Header>
      {tabs}
      {copies === null && <p className="empty">Buscando copias…</p>}
      {copies?.length === 0 && <p className="empty">Todavía no hay copias.</p>}
      <ul className="list">
        {copies?.map((c) => (
          <li key={`${c.name}/${c.complete}`}>
            <Icon name="cloud" />
            <div className="grow">
              <strong>{c.name}</strong>
              <span className="hint">{detail(c)}</span>
            </div>
            {c.complete && <Button aria-label={`Recuperar ${c.name}`} onClick={() => download(c.name)}>Recuperar</Button>}
          </li>
        ))}
      </ul>
      {choosing && (
        <ChooseVault title="Guardar copia de un Vault" action="Copiar" onClose={() => setChoosing(false)} onChoose={(path) => void upload(path)} />
      )}
      {replacing && (
        <Confirm
          title="Ya hay una copia con ese nombre"
          action="Reemplazar"
          onClose={() => setReplacing(null)}
          onConfirm={() => {
            setReplacing(null);
            void upload(replacing, true);
          }}
        >
          {folder
            ? "La copia quedará igual que el Vault actual: lo que hayas quitado del Vault también se quitará de ella."
            : "Se subirá lo que haya cambiado y la copia anterior con el mismo nombre irá a la papelera de Google Drive."}
        </Confirm>
      )}
    </>
  );
}

function ChooseVault({ title, action, onClose, onChoose }: {
  title: string;
  action: string;
  onClose: () => void;
  onChoose: (path: string) => void;
}) {
  const [vaults, setVaults] = useState<VaultInfo[]>([]);
  useEffect(() => {
    Service.Vaults().then((v) => setVaults((v ?? []).filter((i) => modeOf(i))), () => {});
  }, []);
  return (
    <Modal title={title} onClose={onClose}>
      <p className="hint">No hace falta abrir el Vault.</p>
      <ul className="list choices">
        {vaults.map((v) => (
          <li key={v.path}>
            <div className="grow">
              <strong>{v.name}</strong>
              <span className="hint path">{v.path}</span>
            </div>
            <Button aria-label={`${action} ${v.name}`} onClick={() => onChoose(v.path)}>{action}</Button>
          </li>
        ))}
      </ul>
      <div className="actions end">
        <Button onClick={onClose}>Cancelar</Button>
        <Button
          onClick={async () => {
            const path = await pickFolder("Elige un Vault");
            if (path) onChoose(path);
          }}
        >
          Elegir otro
        </Button>
      </div>
    </Modal>
  );
}
