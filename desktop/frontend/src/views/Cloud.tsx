import { useCallback, useEffect, useState } from "react";
import { Service, errorCode, errorText, formatSize, modeOf, pickDestination, pickFile, pickFolder } from "../api";
import type { CloudStatus, CloudVault, VaultInfo } from "../api";
import { Button, Confirm, Header, Icon, Modal, useApp } from "../ui";

export function Cloud({ openVaults }: { openVaults: () => void }) {
  const { notify, run } = useApp();
  const [status, setStatus] = useState<CloudStatus | null>(null);
  const [copies, setCopies] = useState<CloudVault[] | null>(null);
  const [choosing, setChoosing] = useState(false);
  const [replacing, setReplacing] = useState<string | null>(null);

  const loadCopies = useCallback(async () => {
    try {
      setCopies((await Service.CloudVaults()) ?? []);
    } catch (e) {
      setCopies([]);
      notify({ kind: "error", text: errorText(e) });
    }
  }, [notify]);
  const load = useCallback(async () => {
    try {
      const s = await Service.CloudStatus();
      setStatus(s);
      if (s.loggedIn) await loadCopies();
    } catch (e) {
      notify({ kind: "error", text: errorText(e) });
    }
  }, [loadCopies, notify]);
  useEffect(() => void load(), [load]);

  const login = async (client: string) => {
    if (await run("Continúa en el navegador…", () => Service.CloudLogin(client))) await load();
  };
  const logout = async () => {
    try {
      await Service.CloudLogout();
      setCopies(null);
      await load();
    } catch (e) {
      notify({ kind: "error", text: errorText(e) });
    }
  };
  const importClient = async () => {
    const path = await pickFile("Elige el archivo de credenciales de Google");
    if (path) await login(path);
  };

  const upload = async (path: string, replace = false) => {
    setChoosing(false);
    let exists = false;
    const done = await run("Subiendo a Google Drive…", () => {
      const call = Service.CloudUpload(path, replace);
      call.catch((e) => { exists = errorCode(e) === "destination_exists"; });
      return call;
    });
    if (done) notify({ kind: "ok", text: "Copia guardada en Google Drive." });
    if (exists) {
      notify(null);
      setReplacing(path);
    }
    await loadCopies();
  };
  const download = async (name: string) => {
    const output = await pickDestination("Guardar Vault como", name);
    if (output && (await run("Descargando de Google Drive…", () => Service.CloudDownload(name, output)))) {
      notify({ kind: "ok", text: "Vault descargado. Ábrelo en «Mis Vaults» y verifícalo antes de borrar otras copias." });
      openVaults();
    }
  };

  if (!status) return <Header title="Nube" />;
  if (!status.loggedIn) {
    return (
      <>
        <Header title="Nube">Guarda copias de tus Vaults en Google Drive. Todo se cifra antes de salir de este equipo.</Header>
        <section className="dropzone">
          <Icon name="cloud" />
          {status.configured ? (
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
  return (
    <>
      <Header
        title="Nube"
        actions={
          <>
            <Button onClick={logout}>Cerrar sesión</Button>
            <Button kind="primary" onClick={() => setChoosing(true)}><Icon name="plus" /> Subir Vault</Button>
          </>
        }
      >
        Google Drive, {status.email}
      </Header>
      {copies === null && <p className="empty">Consultando Google Drive…</p>}
      {copies?.length === 0 && <p className="empty">No hay Vaults en la nube.</p>}
      <ul className="list">
        {copies?.map((c) => (
          <li key={`${c.name}/${c.complete}`}>
            <Icon name="cloud" />
            <div className="grow">
              <strong>{c.name}</strong>
              <span className="hint">
                {c.complete
                  ? `${new Date(c.created).toLocaleString("es")}, ${formatSize(c.bytes)}`
                  : "Subida interrumpida. Vuelve a subir el Vault para completarla."}
              </span>
            </div>
            {c.complete && <Button aria-label={`Descargar ${c.name}`} onClick={() => download(c.name)}>Descargar</Button>}
          </li>
        ))}
      </ul>
      {choosing && <ChooseVault onClose={() => setChoosing(false)} onChoose={(path) => void upload(path)} />}
      {replacing && (
        <Confirm
          title="Ya hay una copia en la nube"
          action="Reemplazar"
          onClose={() => setReplacing(null)}
          onConfirm={() => {
            setReplacing(null);
            void upload(replacing, true);
          }}
        >
          Se subirá el Vault completo y la copia anterior con el mismo nombre irá a la papelera de Google Drive.
        </Confirm>
      )}
    </>
  );
}

function ChooseVault({ onClose, onChoose }: { onClose: () => void; onChoose: (path: string) => void }) {
  const [vaults, setVaults] = useState<VaultInfo[]>([]);
  useEffect(() => {
    Service.Vaults().then((v) => setVaults((v ?? []).filter((i) => modeOf(i))), () => {});
  }, []);
  return (
    <Modal title="Subir Vault" onClose={onClose}>
      <p className="hint">No hace falta abrir el Vault para subirlo.</p>
      <ul className="list choices">
        {vaults.map((v) => (
          <li key={v.path}>
            <div className="grow">
              <strong>{v.name}</strong>
              <span className="hint path">{v.path}</span>
            </div>
            <Button aria-label={`Subir ${v.name}`} onClick={() => onChoose(v.path)}>Subir</Button>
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
