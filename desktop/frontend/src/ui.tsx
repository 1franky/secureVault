import { createContext, useContext, useEffect, useId, useRef, useState } from "react";
import type { ButtonHTMLAttributes, ReactNode } from "react";
import type { CancellablePromise } from "@wailsio/runtime";
import type { Identity, Mode } from "./api";
import { MIN_PASSWORD } from "./api";

export type Notice = { kind: "ok" | "error"; text: string };

export interface AppContext {
  identities: Identity[];
  refresh: () => Promise<void>;
  notify: (notice: Notice | null) => void;
  /** Ejecuta una operación mostrando su avance. Devuelve null si falla o se cancela. */
  run: <T>(label: string, start: () => CancellablePromise<T>) => Promise<{ value: T } | null>;
}

export const Context = createContext<AppContext | null>(null);
export const useApp = () => useContext(Context)!;

const paths = {
  shield: "M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z",
  home: "M4 11l8-7 8 7v9h-5v-6H9v6H4z",
  lock: "M6 11h12v9H6zM8.5 11V8a3.5 3.5 0 017 0v3",
  unlock: "M6 11h12v9H6zM8.5 11V8a3.5 3.5 0 016.8-1",
  folder: "M3 6h6l2 2h10v11H3z",
  file: "M6 3h8l4 4v14H6zM14 3v4h4",
  key: "M12 9a4 4 0 108 0 4 4 0 00-8 0zM13.2 11.8L4 21M7 18l2.5 2.5",
  cloud: "M7 18a4 4 0 01-.5-8A6 6 0 0118 9.5a4.2 4.2 0 01-.5 8.5z",
  plus: "M12 5v14M5 12h14",
  trash: "M5 7h14M9 7V4h6v3M7 7l1 13h8l1-13",
  check: "M5 12l5 5 9-10",
};

export function Icon({ name }: { name: keyof typeof paths }) {
  return (
    <svg className="icon" viewBox="0 0 24 24" aria-hidden="true">
      <path d={paths[name]} />
    </svg>
  );
}

export function Button({ kind = "secondary", ...props }: ButtonHTMLAttributes<HTMLButtonElement> & { kind?: "primary" | "secondary" | "danger" | "plain" }) {
  return <button type="button" {...props} className={`button ${kind}`} />;
}

export function Header({ title, children, actions }: { title: string; children?: ReactNode; actions?: ReactNode }) {
  return (
    <header className="header">
      <div>
        <h1>{title}</h1>
        {children && <p>{children}</p>}
      </div>
      {actions && <div className="actions">{actions}</div>}
    </header>
  );
}

export function PasswordField({ label, value, onChange, autoFocus }: { label: string; value: string; onChange: (v: string) => void; autoFocus?: boolean }) {
  const id = useId();
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      <input id={id} type="password" autoComplete="off" autoFocus={autoFocus} value={value} onChange={(e) => onChange(e.target.value)} />
    </div>
  );
}

/** Contraseña nueva con confirmación. onChange recibe "" mientras no sea válida. */
export function NewPassword({ onChange }: { onChange: (password: string) => void }) {
  const [first, setFirst] = useState("");
  const [second, setSecond] = useState("");
  const long = [...first].length >= MIN_PASSWORD;
  const update = (a: string, b: string) => {
    setFirst(a);
    setSecond(b);
    onChange([...a].length >= MIN_PASSWORD && a === b ? a : "");
  };
  let hint = `Al menos ${MIN_PASSWORD} caracteres. Si la olvidas, nadie puede recuperarla.`;
  if (long && second && first !== second) hint = "Las contraseñas no coinciden.";
  return (
    <>
      <PasswordField label="Contraseña nueva" value={first} onChange={(v) => update(v, second)} />
      <PasswordField label="Repite la contraseña" value={second} onChange={(v) => update(first, v)} />
      <p className="hint">{hint}</p>
    </>
  );
}

export function IdentitySelect({ value, onChange }: { value: string; onChange: (name: string) => void }) {
  const { identities } = useApp();
  const id = useId();
  return (
    <div className="field">
      <label htmlFor={id}>Identidad</label>
      <select id={id} value={value} onChange={(e) => onChange(e.target.value)}>
        {identities.length === 0 && <option value="">No hay identidades</option>}
        {identities.map((i) => (
          <option key={i.name}>{i.name}</option>
        ))}
      </select>
    </div>
  );
}

const modes: { mode: Mode; label: string; help: string }[] = [
  { mode: "identity", label: "Identidad", help: "Se abre con la identidad guardada en este equipo o con su respaldo." },
  { mode: "password", label: "Contraseña", help: "Se abre en cualquier equipo con la contraseña." },
  { mode: "both", label: "Ambas", help: "Cualquiera de las dos, por separado, permite abrirlo. Siempre crea un Vault." },
];

export interface Protection {
  mode: Mode;
  identity: string;
  password: string;
}

/** Estado inicial: identidad si hay alguna; contraseña en caso contrario. */
export function useProtection() {
  const { identities } = useApp();
  const first = identities.find((i) => i.name === "default")?.name ?? identities[0]?.name ?? "";
  return useState<Protection>({ mode: first ? "identity" : "password", identity: first, password: "" });
}

export const isProtected = (p: Protection) => (p.mode === "password" || p.identity !== "") && (p.mode === "identity" || p.password !== "");

export function ProtectionFields({ value, onChange }: { value: Protection; onChange: (p: Protection) => void }) {
  return (
    <>
      <div className="segmented" role="radiogroup" aria-label="Protección">
        {modes.map((m) => (
          <button key={m.mode} type="button" role="radio" aria-checked={value.mode === m.mode} onClick={() => onChange({ ...value, mode: m.mode, password: "" })}>
            {m.label}
          </button>
        ))}
      </div>
      <p className="hint">{modes.find((m) => m.mode === value.mode)!.help}</p>
      {value.mode !== "password" && <IdentitySelect value={value.identity} onChange={(identity) => onChange({ ...value, identity })} />}
      {value.mode !== "identity" && <NewPassword key={value.mode} onChange={(password) => onChange({ ...value, password })} />}
    </>
  );
}

/** Pide lo necesario para abrir datos protegidos con mode. */
export function CredentialFields({ mode, value, onChange }: { mode: Mode; value: Protection; onChange: (p: Protection) => void }) {
  const usePassword = mode === "password" || value.mode === "password";
  return (
    <>
      {mode === "both" && (
        <div className="segmented" role="radiogroup" aria-label="Abrir con">
          {modes.slice(0, 2).map((m) => (
            <button key={m.mode} type="button" role="radio" aria-checked={usePassword === (m.mode === "password")} onClick={() => onChange({ ...value, mode: m.mode, password: "" })}>
              {m.label}
            </button>
          ))}
        </div>
      )}
      {usePassword ? (
        <PasswordField label="Contraseña" autoFocus value={value.password} onChange={(password) => onChange({ ...value, password })} />
      ) : (
        <IdentitySelect value={value.identity} onChange={(identity) => onChange({ ...value, identity })} />
      )}
    </>
  );
}

/** Credencial que corresponde a lo elegido en CredentialFields, o null si está incompleta. */
export function credentialFor(mode: Mode, p: Protection) {
  if (mode === "password" || p.mode === "password") return p.password ? { identity: "", password: p.password } : null;
  return p.identity ? { identity: p.identity, password: "" } : null;
}

export function Modal({ title, children, onClose }: { title: string; children: ReactNode; onClose?: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  useEffect(() => {
    const dialog = ref.current;
    dialog?.showModal?.();
    return () => dialog?.close?.();
  }, []);
  return (
    <dialog
      ref={ref}
      aria-labelledby={id}
      onCancel={(e) => {
        e.preventDefault();
        onClose?.();
      }}
    >
      <h2 id={id}>{title}</h2>
      {children}
    </dialog>
  );
}

export function Confirm({ title, action, onConfirm, onClose, children }: { title: string; action: string; onConfirm: () => void; onClose: () => void; children: ReactNode }) {
  return (
    <Modal title={title} onClose={onClose}>
      <p>{children}</p>
      <div className="actions end">
        <Button onClick={onClose}>Cancelar</Button>
        <Button kind="danger" onClick={onConfirm}>{action}</Button>
      </div>
    </Modal>
  );
}
