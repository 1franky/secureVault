import { useEffect, useState } from "react";
import { Service, baseName, errorText, formatSize, modeOf, pickDestination, pickFile, pickFolder } from "../api";
import type { Mode, PathInfo } from "../api";
import { Button, CredentialFields, Header, Icon, credentialFor, useApp, useProtection } from "../ui";

export function Decrypt({ initial, openVault }: { initial?: PathInfo; openVault: (item: PathInfo) => void }) {
  const { notify, run } = useApp();
  const [source, setSource] = useState(initial);
  const [output, setOutput] = useState("");
  const [protection, setProtection] = useProtection();

  useEffect(() => {
    if (!source) return;
    let current = true;
    Service.DecryptOutput(source.path).then((o) => current && setOutput(o), () => {});
    return () => {
      current = false;
    };
  }, [source]);

  const select = async (path: string) => {
    if (!path) return;
    try {
      const item = await Service.Inspect(path);
      if (item.kind === "vault") return openVault(item);
      if (item.kind !== "encrypted") {
        return notify({ kind: "error", text: "Elige un archivo .sv o un Vault .svault." });
      }
      notify(null);
      setSource(item);
    } catch (e) {
      notify({ kind: "error", text: errorText(e) });
    }
  };

  const mode = (source ? modeOf(source) : "identity") as Mode;
  const credential = credentialFor(mode, protection);

  const decrypt = async () => {
    if (await run("Descifrando…", () => Service.DecryptFile(source!.path, output, credential!))) {
      notify({ kind: "ok", text: `Descifrado en ${output}` });
      setSource(undefined);
      setProtection({ ...protection, password: "" });
    }
  };
  const verify = async () => {
    if (await run("Verificando…", () => Service.VerifyFile(source!.path, credential!))) {
      notify({ kind: "ok", text: "Correcto: el archivo se puede recuperar completo." });
    }
  };

  return (
    <>
      <Header title="Descifrar">Abre un archivo .sv o un Vault .svault.</Header>
      <section className="dropzone">
        <Icon name="lock" />
        {source ? (
          <>
            <strong>{source.name}</strong>
            <span className="hint">{formatSize(source.size)}</span>
          </>
        ) : (
          <span>Arrastra aquí un archivo .sv o un Vault</span>
        )}
        <div className="actions">
          <Button onClick={async () => select(await pickFile("Elige un archivo .sv"))}>Elegir archivo</Button>
          <Button onClick={async () => select(await pickFolder("Elige un Vault"))}>Elegir Vault</Button>
        </div>
      </section>
      {source && (
        <form
          className="panel"
          onSubmit={(e) => {
            e.preventDefault();
            void decrypt();
          }}
        >
          <CredentialFields mode={mode} value={protection} onChange={setProtection} />
          <h2>Destino</h2>
          <div className="row">
            <span className="path" title={output}>{output ? baseName(output) : "Sin elegir"}</span>
            <Button onClick={async () => setOutput((await pickDestination("Guardar descifrado como", output || source.path)) || output)}>Cambiar</Button>
          </div>
          <div className="actions end">
            <Button onClick={verify} disabled={!credential}>Solo verificar</Button>
            <Button kind="primary" type="submit" disabled={!credential || !output}>Descifrar</Button>
          </div>
        </form>
      )}
    </>
  );
}
