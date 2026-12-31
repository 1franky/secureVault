import { useId, useState } from "react";
import { Service, errorText, pickDestination, pickFile } from "../api";
import { Button, Header, Icon, Modal, NewPassword, PasswordField, useApp } from "../ui";

type Dialog = { type: "create" } | { type: "backup"; name: string } | { type: "import"; path: string };

export function Keys({ keyringError }: { keyringError: string }) {
  const { identities, refresh, notify } = useApp();
  const [dialog, setDialog] = useState<Dialog | null>(null);
  const finish = async (text: string) => {
    await refresh();
    setDialog(null);
    notify({ kind: "ok", text });
  };
  const importBackup = async () => {
    const path = await pickFile("Elige un respaldo de identidad");
    if (path) setDialog({ type: "import", path });
  };
  return (
    <>
      <Header
        title="Identidades"
        actions={
          <>
            <Button onClick={importBackup} disabled={!!keyringError}>Importar respaldo</Button>
            <Button kind="primary" onClick={() => setDialog({ type: "create" })} disabled={!!keyringError}><Icon name="plus" /> Nueva identidad</Button>
          </>
        }
      >
        Claves guardadas en el almacén seguro de tu sistema.
      </Header>
      {keyringError && <div className="notice error" role="alert"><span>El almacén de claves no está disponible. {keyringError}</span></div>}
      <div className="notice">
        <span>Si pierdes tus identidades y contraseñas, los datos no se podrán recuperar. Guarda un respaldo de cada identidad fuera de este equipo.</span>
      </div>
      {identities.length === 0 && !keyringError && <p className="empty">Todavía no hay identidades.</p>}
      <ul className="list">
        {identities.map((i) => (
          <li key={i.name}>
            <Icon name="key" />
            <div className="grow">
              <strong>{i.name}</strong>
              <span className="hint path" title="Clave pública">{i.recipient.slice(0, 40)}…</span>
            </div>
            <Button aria-label={`Crear respaldo de ${i.name}`} onClick={() => setDialog({ type: "backup", name: i.name })}>Crear respaldo</Button>
          </li>
        ))}
      </ul>
      {dialog?.type === "create" && (
        <KeyDialog title="Nueva identidad" action="Crear" withName={identities.length ? "" : "default"} onClose={() => setDialog(null)}
          onSubmit={async (name) => { await Service.GenerateIdentity(name); await finish(`Identidad «${name}» creada. Crea ahora un respaldo.`); }} />
      )}
      {dialog?.type === "import" && (
        <KeyDialog title="Importar respaldo" action="Importar" withName={identities.length ? "" : "default"} password="existing" onClose={() => setDialog(null)}
          onSubmit={async (name, password) => { await Service.ImportIdentity(dialog.path, name, password); await finish(`Identidad «${name}» importada.`); }} />
      )}
      {dialog?.type === "backup" && (
        <KeyDialog title={`Respaldo de ${dialog.name}`} action="Elegir ubicación" password="new" onClose={() => setDialog(null)}
          onSubmit={async (_, password) => {
            const path = await pickDestination("Guardar respaldo", `${dialog.name}-respaldo.age`);
            if (!path) return;
            await Service.BackupIdentity(dialog.name, path, password);
            await finish(`Respaldo guardado en ${path}`);
          }} />
      )}
    </>
  );
}

function KeyDialog({ title, action, withName, password: kind, onSubmit, onClose }: {
  title: string;
  action: string;
  withName?: string;
  password?: "new" | "existing";
  onSubmit: (name: string, password: string) => Promise<void>;
  onClose: () => void;
}) {
  const [name, setName] = useState(withName ?? "");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const id = useId();
  const valid = (withName === undefined || /^[A-Za-z0-9_-]{1,64}$/.test(name)) && (!kind || password !== "");
  const submit = async () => {
    setBusy(true);
    setError("");
    try {
      await onSubmit(name, password);
    } catch (e) {
      setError(errorText(e));
    }
    setBusy(false);
  };
  return (
    <Modal title={title} onClose={onClose}>
      <form onSubmit={(e) => { e.preventDefault(); if (valid && !busy) void submit(); }}>
        {withName !== undefined && (
          <div className="field">
            <label htmlFor={id}>Nombre</label>
            <input id={id} autoFocus maxLength={64} value={name} onChange={(e) => setName(e.target.value)} />
            <p className="hint">Letras sin acento, números, - y _.</p>
          </div>
        )}
        {kind === "new" && <NewPassword onChange={setPassword} />}
        {kind === "existing" && <PasswordField label="Contraseña del respaldo" value={password} onChange={setPassword} />}
        {error && <p className="error-text" role="alert">{error}</p>}
        <div className="actions end">
          <Button onClick={onClose}>Cancelar</Button>
          <Button kind="primary" type="submit" disabled={!valid || busy}>{action}</Button>
        </div>
      </form>
    </Modal>
  );
}
