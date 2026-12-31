import { useCallback, useEffect, useState } from "react";
import { Events } from "@wailsio/runtime";
import { Service, baseName, errorCode, errorText, formatSize, goMode, modeOf, pickDestination, pickFile, pickFolder, plural } from "../api";
import type { Mode, PathInfo, VaultContents, VaultInfo } from "../api";
import { Button, Confirm, CredentialFields, Header, Icon, Modal, NewPassword, ProtectionFields, credentialFor, isProtected, useApp, useProtection } from "../ui";

const modeLabel: Record<Mode, string> = { identity: "Identidad", password: "Contraseña", both: "Identidad o contraseña" };

export function Vaults({ initial }: { initial?: PathInfo }) {
  const { notify } = useApp();
  const [list, setList] = useState<VaultInfo[] | null>(null);
  const [opening, setOpening] = useState<{ path: string; name: string; mode: Mode } | null>(
    initial?.kind === "vault" ? { path: initial.path, name: initial.name, mode: modeOf(initial) as Mode } : null,
  );
  const [creating, setCreating] = useState(false);
  const [contents, setContents] = useState<VaultContents | null>(null);

  const load = useCallback(() => {
    Service.Vaults().then((v) => setList(v ?? []), (e) => notify({ kind: "error", text: errorText(e) }));
  }, [notify]);
  useEffect(load, [load]);
  // Al salir de la vista se descarta la clave del Vault abierto.
  useEffect(() => () => void Service.CloseVault(), []);
  useEffect(
    () =>
      Events.On("vault-locked", () => {
        setContents(null);
        notify({ kind: "ok", text: "El Vault se cerró por inactividad." });
      }),
    [notify],
  );

  if (contents) {
    return (
      <OpenVault
        contents={contents}
        onChange={setContents}
        onClose={() => {
          void Service.CloseVault();
          setContents(null);
          load();
        }}
      />
    );
  }

  const choose = async () => {
    const path = await pickFolder("Elige un Vault");
    if (!path) return;
    try {
      const item = await Service.Inspect(path);
      if (item.kind !== "vault") return notify({ kind: "error", text: "Esa carpeta no es un Vault." });
      notify(null);
      setOpening({ path, name: item.name, mode: modeOf(item) as Mode });
    } catch (e) {
      notify({ kind: "error", text: errorText(e) });
    }
  };

  return (
    <>
      <Header
        title="Mis Vaults"
        actions={
          <>
            <Button onClick={choose}>Abrir otro</Button>
            <Button kind="primary" onClick={() => setCreating(true)}><Icon name="plus" /> Nuevo Vault</Button>
          </>
        }
      >
        Carpetas cifradas que puedes copiar a cualquier sitio.
      </Header>
      {list?.length === 0 && <p className="empty">Todavía no hay Vaults. Crea uno o cifra una carpeta.</p>}
      <ul className="list">
        {list?.map((v) => (
          <li key={v.path}>
            <Icon name="folder" />
            <div className="grow">
              <strong>{v.name}</strong>
              <span className="hint path">{v.path}</span>
            </div>
            {modeOf(v) ? (
              <>
                <span className="hint">{modeLabel[modeOf(v) as Mode]}</span>
                <Button aria-label={`Abrir ${v.name}`} onClick={() => setOpening({ path: v.path, name: v.name, mode: modeOf(v) as Mode })}>Abrir</Button>
              </>
            ) : (
              <span className="hint">No encontrado</span>
            )}
            <Button
              kind="plain"
              aria-label={`Quitar ${v.name} de la lista`}
              title="Quitar de la lista; no elimina el Vault"
              onClick={() => Service.ForgetVault(v.path).then(load, () => {})}
            >
              ×
            </Button>
          </li>
        ))}
      </ul>
      {opening && <OpenDialog vault={opening} onClose={() => setOpening(null)} onOpen={(c) => { setOpening(null); setContents(c); }} />}
      {creating && <CreateDialog onClose={() => setCreating(false)} onCreate={(c) => { setCreating(false); setContents(c); }} />}
    </>
  );
}

function OpenDialog({ vault, onClose, onOpen }: { vault: { path: string; name: string; mode: Mode }; onClose: () => void; onOpen: (c: VaultContents) => void }) {
  const { notify } = useApp();
  const [protection, setProtection] = useProtection();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const credential = credentialFor(vault.mode, protection);
  const open = async () => {
    setBusy(true);
    setError("");
    try {
      const contents = await Service.OpenVault(vault.path, credential!);
      notify(null);
      onOpen(contents);
    } catch (e) {
      setError(errorText(e));
      setBusy(false);
    }
  };
  return (
    <Modal title={`Abrir ${vault.name}`} onClose={onClose}>
      <form onSubmit={(e) => { e.preventDefault(); if (credential && !busy) void open(); }}>
        <CredentialFields mode={vault.mode} value={protection} onChange={setProtection} />
        {error && <p className="error-text" role="alert">{error}</p>}
        <div className="actions end">
          <Button onClick={onClose}>Cancelar</Button>
          <Button kind="primary" type="submit" disabled={!credential || busy}>{busy ? "Abriendo…" : "Abrir"}</Button>
        </div>
      </form>
    </Modal>
  );
}

function CreateDialog({ onClose, onCreate }: { onClose: () => void; onCreate: (c: VaultContents) => void }) {
  const [protection, setProtection] = useProtection();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const create = async () => {
    let path = await pickDestination("Crear Vault", "MisArchivos.svault");
    if (!path) return;
    if (!path.endsWith(".svault")) path += ".svault";
    setBusy(true);
    setError("");
    try {
      onCreate(await Service.CreateVault(path, goMode(protection.mode), protection.identity, protection.password));
    } catch (e) {
      setError(errorText(e));
      setBusy(false);
    }
  };
  return (
    <Modal title="Nuevo Vault" onClose={onClose}>
      <form onSubmit={(e) => { e.preventDefault(); if (isProtected(protection) && !busy) void create(); }}>
        <ProtectionFields value={protection} onChange={setProtection} />
        {error && <p className="error-text" role="alert">{error}</p>}
        <div className="actions end">
          <Button onClick={onClose}>Cancelar</Button>
          <Button kind="primary" type="submit" disabled={!isProtected(protection) || busy}>Elegir ubicación</Button>
        </div>
      </form>
    </Modal>
  );
}

const MAX_ROWS = 500;

function OpenVault({ contents, onChange, onClose }: { contents: VaultContents; onChange: (c: VaultContents) => void; onClose: () => void }) {
  const { notify, run } = useApp();
  const [filter, setFilter] = useState("");
  const [dialog, setDialog] = useState<{ type: "remove"; entry: string } | { type: "replace"; paths: string[] } | { type: "password" } | null>(null);
  const [password, setPassword] = useState("");
  const [damaged, setDamaged] = useState<string[]>([]);

  const entries = contents.entries ?? [];
  const matching = filter ? entries.filter((e) => e.path.toLowerCase().includes(filter.toLowerCase())) : entries;

  const add = useCallback(
    async (paths: string[], replace = false) => {
      const skipped: string[] = [];
      for (let i = 0; i < paths.length; i++) {
        let conflict = false;
        const done = await run(`Añadiendo ${baseName(paths[i])}…`, () => {
          const call = Service.AddToVault(paths[i], replace);
          call.catch((e) => { conflict = errorCode(e) === "entry_exists"; });
          return call;
        });
        if (!done) {
          if (conflict) {
            notify(null);
            setDialog({ type: "replace", paths: paths.slice(i) });
          }
          return;
        }
        onChange(done.value.contents);
        skipped.push(...(done.value.skipped ?? []));
      }
      notify(
        skipped.length
          ? { kind: "error", text: `Añadido. Sin guardar: ${plural(skipped.length, "enlace o archivo especial", "enlaces o archivos especiales")} (${skipped.slice(0, 5).join(", ")}${skipped.length > 5 ? "…" : ""})` }
          : { kind: "ok", text: "Añadido al Vault." },
      );
    },
    [run, notify, onChange],
  );

  useEffect(
    () =>
      Events.On("files-dropped", (e) => {
        if (!document.querySelector("dialog[open]") && e.data?.length) void add(e.data);
      }),
    [add],
  );

  const pick = async (path: Promise<string>) => {
    const p = await path;
    if (p) void add([p]);
  };
  const restore = async () => {
    const output = await pickDestination("Restaurar en una carpeta nueva", await Service.DecryptOutput(contents.path));
    if (output && (await run("Restaurando…", () => Service.RestoreVault(output)))) notify({ kind: "ok", text: `Restaurado en ${output}` });
  };
  const verify = async () => {
    setDamaged([]);
    const done = await run("Verificando…", () => Service.VerifyVault());
    if (!done) return;
    const bad = done.value.damaged ?? [];
    setDamaged(bad);
    notify(
      bad.length
        ? { kind: "error", text: `${plural(bad.length, "archivo no se puede recuperar", "archivos no se pueden recuperar")}.` }
        : { kind: "ok", text: `Verificado: ${plural(done.value.files, "archivo se puede recuperar", "archivos se pueden recuperar")}.` },
    );
  };

  return (
    <div data-open-vault>
      <Header
        title={contents.name}
        actions={<Button onClick={onClose}><Icon name="lock" /> Cerrar Vault</Button>}
      >
        {plural(contents.files, "archivo", "archivos")}, {formatSize(contents.bytes)}. Se cierra solo tras 10 minutos sin uso.
      </Header>
      <div className="actions toolbar">
        <Button kind="primary" onClick={() => pick(pickFile("Elige un archivo"))}>Añadir archivo</Button>
        <Button onClick={() => pick(pickFolder("Elige una carpeta"))}>Añadir carpeta</Button>
        <Button onClick={restore} disabled={entries.length === 0}>Restaurar todo</Button>
        <Button onClick={verify} disabled={entries.length === 0}>Verificar</Button>
        {modeOf(contents) !== "identity" && <Button onClick={() => setDialog({ type: "password" })}>Cambiar contraseña</Button>}
      </div>
      {damaged.length > 0 && (
        <details className="panel" open>
          <summary>Archivos dañados o ausentes</summary>
          <ul>{damaged.map((d) => <li key={d}>{d}</li>)}</ul>
        </details>
      )}
      {entries.length === 0 ? (
        <p className="empty">El Vault está vacío. Arrastra aquí archivos o carpetas.</p>
      ) : (
        <>
          <input type="search" aria-label="Buscar en el Vault" placeholder="Buscar" value={filter} onChange={(e) => setFilter(e.target.value)} />
          <ul className="list compact">
            {matching.slice(0, MAX_ROWS).map((e) => (
              <li key={e.path}>
                <Icon name={e.isDir ? "folder" : "file"} />
                <span className="grow path">{e.path}</span>
                {!e.isDir && <span className="hint">{formatSize(e.size)}</span>}
                <Button kind="plain" aria-label={`Quitar ${e.path}`} onClick={() => setDialog({ type: "remove", entry: e.path })}><Icon name="trash" /></Button>
              </li>
            ))}
          </ul>
          {matching.length > MAX_ROWS && <p className="hint">Se muestran {MAX_ROWS} de {matching.length}. Usa la búsqueda para ver el resto.</p>}
          {matching.length === 0 && <p className="empty">Nada coincide con la búsqueda.</p>}
        </>
      )}
      {dialog?.type === "remove" && (
        <Confirm
          title="Quitar del Vault"
          action="Quitar"
          onClose={() => setDialog(null)}
          onConfirm={async () => {
            const { entry } = dialog;
            setDialog(null);
            const done = await run("Quitando…", () => Service.RemoveFromVault(entry));
            if (done) onChange(done.value);
          }}
        >
          Se eliminará <strong>{dialog.entry}</strong> del Vault, con todo su contenido si es una carpeta. No se puede deshacer.
        </Confirm>
      )}
      {dialog?.type === "replace" && (
        <Confirm
          title="Ya existe en el Vault"
          action="Reemplazar"
          onClose={() => setDialog(null)}
          onConfirm={async () => {
            const [first, ...rest] = dialog.paths;
            setDialog(null);
            await add([first], true);
            if (rest.length) await add(rest);
          }}
        >
          El Vault ya contiene <strong>{baseName(dialog.paths[0])}</strong>. Si lo reemplazas, se perderá la versión guardada.
        </Confirm>
      )}
      {dialog?.type === "password" && (
        <Modal title="Cambiar contraseña" onClose={() => setDialog(null)}>
          <form
            onSubmit={async (e) => {
              e.preventDefault();
              if (!password) return;
              setDialog(null);
              if (await run("Cambiando contraseña…", () => Service.ChangeVaultPassword(password))) notify({ kind: "ok", text: "Contraseña cambiada." });
              setPassword("");
            }}
          >
            <NewPassword onChange={setPassword} />
            <p className="hint">Las copias anteriores del Vault se seguirán abriendo con la contraseña antigua.</p>
            <div className="actions end">
              <Button onClick={() => setDialog(null)}>Cancelar</Button>
              <Button kind="primary" type="submit" disabled={!password}>Cambiar</Button>
            </div>
          </form>
        </Modal>
      )}
    </div>
  );
}
