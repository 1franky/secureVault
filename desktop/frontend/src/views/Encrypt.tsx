import { useEffect, useState } from "react";
import { Service, baseName, errorText, formatSize, goMode, pickDestination, pickFile, pickFolder, plural } from "../api";
import type { PathInfo } from "../api";
import { Button, Header, Icon, ProtectionFields, isProtected, useApp, useProtection } from "../ui";

export function Encrypt({ initial, openVault }: { initial?: PathInfo; openVault: (item: PathInfo) => void }) {
  const { notify, run } = useApp();
  const [source, setSource] = useState(initial);
  const [output, setOutput] = useState("");
  const [custom, setCustom] = useState(false);
  const [protection, setProtection] = useProtection();
  const [result, setResult] = useState<{ output: string; isVault: boolean; text: string; skipped: string[] } | null>(null);
  const { mode } = protection;

  useEffect(() => {
    if (!source || custom) return;
    let current = true;
    Service.EncryptOutput(source.path, goMode(mode)).then(
      (o) => current && setOutput(o),
      (e) => current && notify({ kind: "error", text: errorText(e) }),
    );
    return () => {
      current = false;
    };
  }, [source, mode, custom, notify]);

  const select = async (path: string) => {
    if (!path) return;
    try {
      setSource(await Service.Inspect(path));
      setCustom(false);
      setResult(null);
      notify(null);
    } catch (e) {
      notify({ kind: "error", text: errorText(e) });
    }
  };

  const encrypt = async () => {
    const done = await run("Cifrando…", () => Service.Encrypt({ source: source!.path, output, mode: goMode(mode), identity: protection.identity, password: protection.password }));
    if (!done) return;
    const r = done.value;
    setResult({ output: r.output, isVault: r.isVault, skipped: r.skipped ?? [], text: `${plural(r.files, "archivo cifrado", "archivos cifrados")} (${formatSize(r.bytes)})` });
    setSource(undefined);
    setCustom(false);
    setProtection({ ...protection, password: "" });
  };

  return (
    <>
      <Header title="Cifrar">El original no se modifica ni se elimina.</Header>
      {result && (
        <section className="panel" role="status">
          <h2><Icon name="check" /> {result.text}</h2>
          <p className="path">{result.output}</p>
          {result.skipped.length > 0 && (
            <details open>
              <summary>Sin guardar: {plural(result.skipped.length, "enlace o archivo especial", "enlaces o archivos especiales")}</summary>
              <ul>{result.skipped.map((s) => <li key={s}>{s}</li>)}</ul>
            </details>
          )}
          {result.isVault && (
            <Button onClick={() => Service.Inspect(result.output).then(openVault, (e) => notify({ kind: "error", text: errorText(e) }))}>Abrir Vault</Button>
          )}
        </section>
      )}
      <section className="dropzone">
        <Icon name={source?.kind === "folder" ? "folder" : "file"} />
        {source ? (
          <>
            <strong>{source.name}</strong>
            {source.kind !== "folder" && source.kind !== "vault" && <span className="hint">{formatSize(source.size)}</span>}
          </>
        ) : (
          <span>Arrastra aquí un archivo o una carpeta</span>
        )}
        <div className="actions">
          <Button onClick={async () => select(await pickFile("Elige un archivo"))}>Elegir archivo</Button>
          <Button onClick={async () => select(await pickFolder("Elige una carpeta"))}>Elegir carpeta</Button>
        </div>
      </section>
      {source && (
        <form
          className="panel"
          onSubmit={(e) => {
            e.preventDefault();
            void encrypt();
          }}
        >
          <h2>Protección</h2>
          <ProtectionFields value={protection} onChange={setProtection} />
          <h2>Destino</h2>
          <div className="row">
            <span className="path" title={output}>{baseName(output)}</span>
            <Button
              onClick={async () => {
                const chosen = await pickDestination("Guardar cifrado como", output);
                if (chosen) {
                  setOutput(chosen);
                  setCustom(true);
                }
              }}
            >
              Cambiar
            </Button>
          </div>
          <div className="actions end">
            <Button kind="primary" type="submit" disabled={!output || !isProtected(protection)}>Cifrar</Button>
          </div>
        </form>
      )}
    </>
  );
}
