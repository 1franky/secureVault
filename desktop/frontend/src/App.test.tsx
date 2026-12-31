import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  handlers: {} as Record<string, ((e: { data: unknown }) => void)[]>,
  openFile: vi.fn(),
  saveFile: vi.fn(),
  service: {} as Record<string, ReturnType<typeof vi.fn>>,
}));

vi.mock("@wailsio/runtime", () => ({
  Dialogs: { OpenFile: mocks.openFile, SaveFile: mocks.saveFile },
  Events: {
    On: (name: string, fn: (e: { data: unknown }) => void) => {
      (mocks.handlers[name] ??= []).push(fn);
      return () => void (mocks.handlers[name] = mocks.handlers[name].filter((f) => f !== fn));
    },
  },
}));
vi.mock("../bindings/github.com/1franky/secureVault/adapters/desktop", () => ({ Service: mocks.service }));

import App from "./App";

// jsdom no implementa los diálogos modales.
HTMLDialogElement.prototype.showModal = function () { this.open = true; };
HTMLDialogElement.prototype.close = function () { this.open = false; };

const emit = (name: string, data: unknown) => mocks.handlers[name]?.forEach((fn) => fn({ data }));
const failure = (code: string) => Object.assign(new Error("detalle"), { cause: { code, message: "detalle" } });
const contents = { path: "/v.svault", name: "v.svault", mode: "both", files: 1, bytes: 5, entries: [{ path: "a.txt", isDir: false, size: 5 }] };

beforeEach(() => {
  for (const key of Object.keys(mocks.handlers)) delete mocks.handlers[key];
  Object.assign(mocks.service, {
    Status: vi.fn(async () => ({ version: "prueba", keyringError: "", identities: [{ name: "default", recipient: "age1pq1" + "x".repeat(60) }] })),
    Vaults: vi.fn(async () => [{ path: "/v.svault", name: "v.svault", mode: "both" }]),
    Inspect: vi.fn(async (path: string) => ({ path, name: "foto.jpg", kind: "file", mode: "", size: 10 })),
    EncryptOutput: vi.fn(async () => "/foto.jpg.sv"),
    DecryptOutput: vi.fn(async () => "/foto.jpg"),
    Encrypt: vi.fn(async () => ({ output: "/foto.jpg.sv", isVault: false, files: 1, bytes: 10, skipped: ["enlace"] })),
    OpenVault: vi.fn(async () => contents),
    AddToVault: vi.fn(async () => ({ contents, skipped: [] })),
    RemoveFromVault: vi.fn(async () => ({ ...contents, files: 0, bytes: 0, entries: [] })),
    CloseVault: vi.fn(async () => {}),
    CloudStatus: vi.fn(async () => ({ configured: true, loggedIn: true, email: "a@example.com" })),
    CloudVaults: vi.fn(async () => [
      { name: "v.svault", created: "2026-01-02T03:04:05Z", complete: true, files: 1, bytes: 5 },
      { name: "w.svault", created: "2026-01-02T03:04:05Z", complete: false, files: 0, bytes: 0 },
    ]),
    CloudLogin: vi.fn(async () => {}),
    CloudUpload: vi.fn(async () => ""),
    CloudFolders: vi.fn(async () => ({ selected: "", places: [{ name: "iCloud Drive", path: "/icloud/SecureVault" }] })),
    SetCloudFolder: vi.fn(async () => {}),
    AutoCopies: vi.fn(async () => []),
    SetAutoCopy: vi.fn(async () => {}),
    RetryAutoCopies: vi.fn(async () => {}),
  });
});
afterEach(cleanup);

const click = (name: string | RegExp, role = "button") => screen.findByRole(role, { name }).then((b) => fireEvent.click(b));
const type = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });

async function drop(...paths: string[]) {
  await screen.findByRole("navigation");
  emit("files-dropped", paths);
}

async function openVault() {
  await screen.findByRole("navigation");
  await click("Mis Vaults");
  await click("Abrir v.svault");
  await click("Abrir");
  await screen.findByRole("heading", { name: "v.svault" });
  // La vista empieza a escuchar los archivos soltados después de mostrarse.
  await waitFor(() => {
    expect(mocks.handlers["files-dropped"].length).toBe(2);
    expect(document.querySelector("dialog[open]")).toBeNull();
  });
}

test("cifra un archivo arrastrado e informa de lo omitido", async () => {
  render(<App />);
  await drop("/foto.jpg");
  await screen.findByText("foto.jpg.sv");
  fireEvent.submit(document.querySelector("form")!);
  await screen.findByText(/1 archivo cifrado/);
  screen.getByText("enlace");
  expect(mocks.service.Encrypt).toHaveBeenCalledWith({ source: "/foto.jpg", output: "/foto.jpg.sv", mode: "identity", identity: "default", password: "" });
});

test("no permite cifrar hasta que la contraseña es larga y coincide", async () => {
  render(<App />);
  await drop("/foto.jpg");
  await click("Contraseña", "radio");
  const submit = () => document.querySelector<HTMLButtonElement>("button[type=submit]")!;
  type("Contraseña nueva", "corta");
  type("Repite la contraseña", "corta");
  expect(submit().disabled).toBe(true);
  type("Contraseña nueva", "contraseña larga");
  expect(submit().disabled).toBe(true);
  screen.getByText("Las contraseñas no coinciden.");
  type("Repite la contraseña", "contraseña larga");
  expect(submit().disabled).toBe(false);
});

test("muestra el error y permite reintentar", async () => {
  mocks.service.Encrypt.mockRejectedValueOnce(failure("destination_exists"));
  render(<App />);
  await drop("/foto.jpg");
  await screen.findByText("foto.jpg.sv");
  fireEvent.submit(document.querySelector("form")!);
  expect((await screen.findByRole("alert")).textContent).toContain("El destino ya existe");
  expect(document.querySelector("form")).toBeTruthy();
});

test("muestra el avance y cancela la operación", async () => {
  let reject!: (e: unknown) => void;
  const cancel = vi.fn(() => reject(Object.assign(new Error(), { name: "CancelError" })));
  mocks.service.Encrypt.mockReturnValueOnce(Object.assign(new Promise((_, r) => (reject = r)), { cancel }));
  render(<App />);
  await drop("/foto.jpg");
  await screen.findByText("foto.jpg.sv");
  fireEvent.submit(document.querySelector("form")!);
  await screen.findByText("Cifrando…");
  emit("progress", { done: 50, total: 200 });
  await screen.findByText(/25 %/);
  fireEvent.click(screen.getByText("Cancelar"));
  await screen.findByText(/Operación cancelada/);
  expect(cancel).toHaveBeenCalled();
});

test("quitar un elemento exige confirmación", async () => {
  render(<App />);
  await openVault();
  await click("Quitar a.txt");
  expect(mocks.service.RemoveFromVault).not.toHaveBeenCalled();
  fireEvent.click(await screen.findByText("Quitar"));
  await screen.findByText(/El Vault está vacío/);
  expect(mocks.service.RemoveFromVault).toHaveBeenCalledWith("a.txt");
});

test("reemplazar un elemento exige confirmación", async () => {
  mocks.service.AddToVault.mockRejectedValueOnce(failure("entry_exists"));
  render(<App />);
  await openVault();
  emit("files-dropped", ["/a.txt"]);
  fireEvent.click(await screen.findByText("Reemplazar"));
  await screen.findByText("Añadido al Vault.");
  expect(mocks.service.AddToVault.mock.calls).toEqual([["/a.txt", false], ["/a.txt", true]]);
});

test("cierra el Vault por inactividad y al salir de la vista", async () => {
  render(<App />);
  await openVault();
  emit("vault-locked", null);
  await screen.findByText(/se cerró por inactividad/);
  expect(screen.queryByText("a.txt")).toBeNull();
  mocks.service.CloseVault.mockClear();
  await click("Inicio");
  await waitFor(() => expect(mocks.service.CloseVault).toHaveBeenCalled());
});

test("sin identidades propone usar contraseña", async () => {
  mocks.service.Status.mockResolvedValue({ version: "prueba", keyringError: "", identities: [] });
  render(<App />);
  await screen.findByText(/Aún no tienes una identidad/);
  await drop("/foto.jpg");
  expect((await screen.findByRole("radio", { name: "Contraseña" })).getAttribute("aria-checked")).toBe("true");
});

test("la primera conexión pide el archivo de credenciales", async () => {
  mocks.service.CloudStatus.mockResolvedValueOnce({ configured: false, loggedIn: false, email: "" });
  mocks.openFile.mockResolvedValueOnce("/cliente.json");
  render(<App />);
  await click("Nube");
  await click("Elegir archivo de credenciales");
  await screen.findByText(/a@example.com/);
  expect(mocks.service.CloudLogin).toHaveBeenCalledWith("/cliente.json");
  expect(screen.queryByRole("button", { name: "Recuperar w.svault" })).toBeNull();
});

test("reemplazar una copia en la nube exige confirmación", async () => {
  mocks.service.CloudUpload.mockRejectedValueOnce(failure("destination_exists"));
  render(<App />);
  await click("Nube");
  await click(/Guardar copia/);
  await click("Copiar v.svault");
  fireEvent.click(await screen.findByText("Reemplazar"));
  await screen.findByText("Copia guardada en Google Drive.");
  expect(mocks.service.CloudUpload.mock.calls).toEqual([["", "/v.svault", false], ["", "/v.svault", true]]);
});

test("guarda copias en la carpeta de iCloud y avisa de lo que conserva", async () => {
  mocks.service.SetCloudFolder.mockImplementation(async (selected: string) => {
    mocks.service.CloudFolders.mockResolvedValue({ selected, places: [] });
  });
  mocks.service.CloudUpload.mockResolvedValueOnce("v (anterior).svault");
  render(<App />);
  await click("Nube");
  await click("iCloud, Proton u otra carpeta", "radio");
  await click("Usar iCloud Drive");
  await screen.findByText("/icloud/SecureVault");
  expect(mocks.service.CloudVaults).toHaveBeenLastCalledWith("/icloud/SecureVault");
  await screen.findByText("Incompleta, o todavía se está sincronizando.");
  await click(/Guardar copia/);
  await click("Copiar v.svault");
  await screen.findByText(/se conserva como «v \(anterior\).svault»/);
  expect(mocks.service.CloudUpload).toHaveBeenCalledWith("/icloud/SecureVault", "/v.svault", false);
});

test("activa la copia automática y avisa de los conflictos", async () => {
  const copy = { vault: "/v.svault", name: "v.svault", folder: "", state: "pending", code: "", message: "", time: null };
  render(<App />);
  await click("Nube");
  await click("Activar para un Vault");
  await click("Activar v.svault");
  await waitFor(() => expect(mocks.service.SetAutoCopy).toHaveBeenCalledWith("/v.svault", "", true));

  mocks.service.AutoCopies.mockResolvedValue([copy]);
  emit("auto-copy", null);
  await screen.findByText("Pendiente de copiar.");
  expect(screen.queryByLabelText("Hay copias automáticas sin hacer")).toBeNull();

  mocks.service.AutoCopies.mockResolvedValue([{ ...copy, state: "conflict" }]);
  emit("auto-copy", null);
  await screen.findByLabelText("Hay copias automáticas sin hacer");
  await click("Reemplazar copia");
  expect(mocks.service.CloudUpload).not.toHaveBeenCalled();
  await click("Reemplazar");
  await waitFor(() => expect(mocks.service.CloudUpload).toHaveBeenCalledWith("", "/v.svault", true));

  await click("Desactivar la copia automática de v.svault");
  await waitFor(() => expect(mocks.service.SetAutoCopy).toHaveBeenLastCalledWith("/v.svault", "", false));
});
