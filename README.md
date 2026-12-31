# SecureVault

Herramienta local-first para cifrar archivos y carpetas en Windows, macOS y Linux.

> **Estado:** en desarrollo. La CLI funciona, pero no debe usarse todavía como
> única copia de información importante.

- [Especificación técnica](SecureVault-Technical-Specification.md)
- [Comandos](docs/cli.md)
- [Arquitectura](docs/arquitectura.md)

## Inicio rápido

```bash
go build -o bin/ ./cmd/securevault

bin/securevault key generate                 # Crea tu identidad
bin/securevault key backup -o respaldo.age   # Guárdalo en otro lugar
bin/securevault encrypt ./MisDocumentos      # Crea MisDocumentos.svault
bin/securevault verify ./MisDocumentos.svault
bin/securevault decrypt ./MisDocumentos.svault
```

## Desarrollo

Requiere Go 1.27 o posterior. Con la configuración predeterminada, Go descarga
la versión exacta fijada en `go.mod`.

```bash
go run ./cmd/securevault version
gofmt -l .
go vet ./...
go test -race ./...
```

## Flujo de ramas

```text
feature/task-xxxx  --PR-->  develop  --PR-->  main
```

- Nadie publica directamente en `main` ni en `develop`.
- `main` solo recibe pull requests desde `develop`.
- `develop` solo recibe pull requests desde `feature/task-xxxx`, donde `xxxx`
  es el número de tarea de cuatro dígitos (por ejemplo, `feature/task-0001`).

```bash
git switch develop && git pull
git switch -c feature/task-0002
git push -u origin feature/task-0002
gh pr create --base develop
```
