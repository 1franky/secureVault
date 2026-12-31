import { useEffect, useState } from "react";
import type { View } from "../App";
import { Service, plural } from "../api";
import type { Status } from "../api";
import { Button, Icon } from "../ui";

export function Home({ status, go }: { status: Status; go: (view: View) => void }) {
  const [vaults, setVaults] = useState<number | null>(null);
  useEffect(() => {
    Service.Vaults().then((v) => setVaults(v?.length ?? 0), () => setVaults(0));
  }, []);
  const identities = status.identities?.length ?? 0;
  return (
    <>
      <section className="hero">
        <Icon name="shield" />
        <h1>SecureVault</h1>
        <p>Cifra tus archivos en este equipo antes de guardarlos o subirlos a donde quieras.</p>
        <div className="actions">
          <Button kind="primary" onClick={() => go("encrypt")}>Cifrar</Button>
          <Button onClick={() => go("decrypt")}>Descifrar</Button>
        </div>
        <p className="hint">También puedes arrastrar aquí un archivo, una carpeta o un Vault.</p>
      </section>
      {status.keyringError ? (
        <div className="notice error" role="alert">
          <span>El almacén de claves del sistema no está disponible: solo puedes usar contraseñas. {status.keyringError}</span>
        </div>
      ) : (
        identities === 0 && (
          <div className="notice">
            <span>Aún no tienes una identidad. Con ella puedes cifrar sin escribir una contraseña cada vez.</span>
            <Button onClick={() => go("keys")}>Crear identidad</Button>
          </div>
        )
      )}
      <div className="cards">
        <button type="button" className="card" onClick={() => go("vaults")}>
          <Icon name="folder" />
          <strong>{vaults === null ? "…" : plural(vaults, "Vault reciente", "Vaults recientes")}</strong>
        </button>
        <button type="button" className="card" onClick={() => go("keys")}>
          <Icon name="key" />
          <strong>{plural(identities, "identidad guardada", "identidades guardadas")}</strong>
        </button>
      </div>
    </>
  );
}
