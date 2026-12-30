# SecureVault --- Especificación técnica y guía de implementación

**Estado:** Propuesta inicial\
**Lenguaje principal:** Go\
**Plataformas objetivo:** Windows, macOS y Linux\
**Interfaces:** CLI y aplicación de escritorio\
**Prioridad:** Seguridad, recuperación de datos, portabilidad y
simplicidad de mantenimiento

------------------------------------------------------------------------

## 1. Objetivo del proyecto

SecureVault es una herramienta local-first para cifrar archivos y
carpetas de cualquier tipo, de forma que el usuario pueda almacenar los
resultados localmente o subirlos a servicios de almacenamiento en la
nube sin exponer el contenido original.

El proyecto debe ofrecer:

1.  Una aplicación de escritorio multiplataforma.
2.  Una herramienta de línea de comandos (CLI).
3.  Un motor de cifrado compartido por ambas interfaces.
4.  Gestión de claves mediante identidades criptográficas, contraseñas
    maestras o ambas modalidades.
5.  Cifrado y descifrado de archivos individuales y directorios.
6.  Un formato de Vault que permita organizar y verificar objetos
    cifrados.
7.  Integración manual y, en una fase posterior, automática con
    proveedores de nube.

La nube nunca será necesaria para cifrar o descifrar. El cifrado debe
realizarse localmente antes de cualquier transferencia.

## 2. Principios y requisitos no negociables

-   No diseñar algoritmos criptográficos propios.
-   Utilizar bibliotecas criptográficas establecidas y revisar sus
    versiones y documentación.
-   No transmitir archivos sin cifrar a proveedores de nube.
-   No almacenar contraseñas ni claves privadas en texto plano junto a
    los archivos cifrados.
-   No borrar los originales automáticamente después de cifrar.
-   No sobrescribir archivos durante el descifrado sin autorización
    explícita.
-   No considerar una operación completada hasta cerrar correctamente
    los archivos y validar sus resultados.
-   Mantener compatibilidad entre Windows, macOS y Linux.
-   Procesar archivos grandes mediante streaming; no cargar archivos
    completos en memoria.
-   Evitar que nombres, rutas y metadatos sensibles queden expuestos en
    manifiestos o logs.
-   No registrar secretos, contraseñas, claves privadas ni contenido de
    archivos.
-   Documentar las decisiones criptográficas y los cambios del formato
    de almacenamiento.
-   No afirmar que el producto está listo para proteger información
    crítica hasta completar pruebas de seguridad y recuperación.

## 3. Decisiones tecnológicas propuestas

  -----------------------------------------------------------------------
  Área                    Tecnología propuesta    Notas
  ----------------------- ----------------------- -----------------------
  Backend y lógica        Go                      Lenguaje único para el
  principal                                       núcleo, CLI y backend
                                                  de escritorio

  Cifrado de archivos     `filippo.io/age`        Utilizar su API de Go y
                                                  formatos soportados

  CLI                     Cobra                   Comandos y subcomandos

  GUI                     Wails v3                Verificar el estado y
                                                  documentación de la
                                                  versión antes de
                                                  fijarla

  Frontend                TypeScript + React      Interfaz de escritorio

  Persistencia local      SQLite                  Índices y estado; nunca
                                                  guardar secretos en
                                                  claro

  Configuración           JSON                    Preferencias no
                                                  secretas

  Pruebas                 `testing` de Go         Unitarias, integración
                                                  y pruebas de
                                                  recuperación

  CI                      GitHub Actions          Matrices para Windows,
                                                  macOS y Linux
  -----------------------------------------------------------------------

### 3.1 Criptografía

Usar `filippo.io/age` como primera opción para cifrado de archivos.
Confirmar en la versión seleccionada la API concreta para:

-   Identidades X25519.
-   Destinatarios X25519.
-   Destinatarios basados en contraseña Scrypt.
-   Cifrado y descifrado mediante `io.Reader` / `io.Writer`.
-   Múltiples destinatarios para un mismo archivo.

No asumir APIs ni inventar nombres de tipos: consultar la documentación
y los ejemplos de la versión fijada en `go.mod`.

La modalidad de contraseña debe utilizar el mecanismo de contraseña de
age, que emplea Scrypt. No implementar una derivación de claves propia.

### 3.2 Modos de protección

SecureVault debe soportar tres modos:

-   **identity:** cifrado para una identidad age administrada por el
    usuario.
-   **password:** cifrado mediante una contraseña larga elegida por el
    usuario.
-   **both:** el mismo objeto cifrado para dos vías de recuperación:
    identidad y contraseña. Verificar que la biblioteca age seleccionada
    permite múltiples destinatarios y probar ambos caminos de
    descifrado.

En el modo `both`, una persona que posea cualquiera de las dos
credenciales podrá descifrar el objeto. Explicar claramente esta
propiedad al usuario.

No confundir una identidad age (cifrado asimétrico: destinatario público
e identidad privada) con una clave simétrica compartida.

### 3.3 Gestión de secretos

-   La identidad privada debe protegerse mediante el almacén seguro del
    sistema operativo cuando sea posible: macOS Keychain, Windows
    Credential Manager/DPAPI o Secret Service/libsecret en Linux.
-   Si se exporta una identidad para respaldo, debe ser un archivo de
    respaldo cifrado/protegido y debe incluir instrucciones claras de
    recuperación.
-   Nunca almacenar la contraseña maestra en SQLite, JSON, logs o
    archivos temporales.
-   No aceptar contraseñas como argumentos de CLI, ya que pueden
    aparecer en el historial o en la lista de procesos.
-   Preferir prompts interactivos o mecanismos de entrada seguros.
-   La modalidad dual requiere respaldar ambas vías si el usuario quiere
    mantener ambas disponibles.
-   Definir con cuidado la política de bloqueo, timeout y limpieza de
    secretos en memoria; Go no garantiza borrado perfecto de todas las
    copias de memoria.

## 4. Arquitectura

Adoptar una arquitectura modular inspirada en Clean Architecture /
arquitectura hexagonal, sin crear abstracciones innecesarias.

### 4.1 Capas

1.  **Interfaces**
    -   CLI. 
    -   Desktop GUI.
2.  **Application**
    -   Casos de uso y orquestación.
    -   No debe depender de Wails, React, Cobra ni proveedores
        concretos.
3.  **Domain**
    -   Entidades, tipos de dominio, reglas e interfaces necesarias.
4.  **Infrastructure**
    -   Implementaciones criptográficas.
    -   Sistema de archivos.
    -   SQLite.
    -   Almacenes seguros del sistema operativo.
    -   Adaptadores de nube.

El núcleo no debe importar paquetes de GUI, CLI ni proveedores de nube.

### 4.2 Estructura inicial propuesta

``` text
securevault/
├── cmd/
│   ├── securevault/          # Aplicación de escritorio / entrypoint Wails
│   └── securevault-cli/      # CLI
├── internal/
│   ├── domain/
│   │   ├── vault.go
│   │   ├── object.go
│   │   ├── key.go
│   │   └── errors.go
│   ├── application/
│   │   ├── encrypt/
│   │   ├── decrypt/
│   │   ├── verify/
│   │   ├── vault/
│   │   ├── backup/
│   │   └── sync/
│   ├── crypto/
│   │   ├── age.go
│   │   ├── identity.go
│   │   ├── passphrase.go
│   │   └── recipients.go
│   ├── files/
│   │   ├── file.go
│   │   ├── directory.go
│   │   ├── archive.go
│   │   └── processor.go
│   ├── keys/
│   │   ├── manager.go
│   │   ├── storage.go
│   │   └── backup.go
│   ├── vault/
│   │   ├── manager.go
│   │   ├── manifest.go
│   │   └── repository.go
│   ├── cloud/
│   │   ├── provider.go
│   │   └── local/
│   └── config/
│       └── config.go
├── adapters/
│   ├── cli/
│   └── desktop/
├── desktop/
│   └── frontend/
├── migrations/
├── tests/
├── docs/
├── go.mod
├── go.sum
└── README.md
```

La estructura puede ajustarse durante M01 si existe una razón concreta.
No crear paquetes vacíos ni interfaces que todavía no tengan un
consumidor real.

## 5. Casos de uso principales

### 5.1 Cifrar archivo

Entrada: - Ruta de origen. - Destino. - Modo de protección. -
Identidad/destinatario y/o contraseña. - Opciones de sobrescritura, si
corresponde.

Comportamiento: 1. Validar origen y destino. 2. Obtener credenciales de
forma segura. 3. Crear un archivo temporal en el directorio de destino.
4. Cifrar mediante streaming. 5. Cerrar y sincronizar el archivo. 6.
Validar que la operación terminó correctamente. 7. Renombrar
atómicamente el temporal al destino cuando el sistema de archivos lo
permita. 8. Conservar el original.

### 5.2 Descifrar archivo

1.  Validar el archivo de entrada.
2.  Solicitar la identidad o contraseña necesaria.
3.  Descifrar hacia un temporal.
4.  No publicar el resultado hasta que la autenticación y el descifrado
    terminen correctamente.
5.  Validar la ruta de destino y evitar sobrescrituras accidentales.
6.  Renombrar el temporal al destino.
7.  Limpiar temporales incompletos ante errores.

### 5.3 Cifrar directorios

Diseñar un formato de contenedor que conserve la estructura de
directorios. Se puede evaluar `archive/tar` como empaquetado interno,
pero el archivo de metadatos y el contenido deben quedar dentro del
flujo cifrado.

Requisitos: - Conservar rutas relativas. - Rechazar rutas absolutas y
traversal (`..`) durante la restauración. - No seguir enlaces simbólicos
de forma insegura. - Definir explícitamente el tratamiento de enlaces
simbólicos, permisos y timestamps. - Evitar extraer archivos fuera del
directorio de destino. - Soportar archivos vacíos y directorios
vacíos. - Definir comportamiento ante archivos que cambian durante el
cifrado.

### 5.4 Verificación

La verificación debe comprobar la autenticidad criptográfica descifrando
a un destino temporal o a un sink seguro, según las capacidades de la
biblioteca. No afirmar que se ha verificado el contenido si solo se
comprobó que el archivo existe.

## 6. Formato Vault

Un Vault agrupa objetos cifrados y un manifiesto cifrado.

Ejemplo conceptual:

``` text
MisFotos.svault/
├── manifest.sv
└── objects/
    ├── <object-id-1>.sv
    ├── <object-id-2>.sv
    └── <object-id-3>.sv
```

El manifiesto puede contener: - Versión del formato. - Identificador del
Vault. - Identificadores de objetos. - Rutas y nombres originales. -
Tamaños. - Timestamps que se decida conservar. - Metadatos necesarios
para restauración y sincronización.

El manifiesto debe cifrarse. Los nombres de objetos visibles en el
directorio deben ser identificadores opacos, no nombres originales.

Definir y documentar: - Versión del formato. - Codificación y
serialización. - Identificadores de objetos. - Política de actualización
del manifiesto. - Compatibilidad hacia adelante y hacia atrás. -
Migraciones de formato. - Tratamiento de archivos duplicados. -
Integridad y consistencia entre manifiesto y objetos.

No diseñar deduplicación basada en hashes visibles del contenido sin
analizar primero la filtración de igualdad y otros metadatos.

## 7. Nube

La integración con nube es posterior al MVP.

Definir una interfaz de proveedor solo cuando los casos de uso estén
claros. Una forma inicial posible:

``` go
type CloudProvider interface {
    Upload(ctx context.Context, object UploadObject) error
    Download(ctx context.Context, id string, dst io.Writer) error
    Delete(ctx context.Context, id string) error
    List(ctx context.Context) ([]CloudObject, error)
    Exists(ctx context.Context, id string) (bool, error)
}
```

Revisar y adaptar las firmas a los requisitos reales de streaming,
tamaños, reanudación y metadatos. Evitar interfaces que no se puedan
implementar correctamente en todos los proveedores.

Orden de implementación: 1. Operación manual: cifrar localmente y
subir/descargar manualmente. 2. Primer proveedor de nube, elegido al
comenzar esa fase. 3. Proveedores adicionales. 4. Sincronización
incremental. 5. Resolución de conflictos y reintentos.

La sincronización debe contemplar: - Subidas interrumpidas. - Descargas
parciales. - Reintentos idempotentes. - Conflictos entre versiones. -
Eliminaciones. - Estado remoto/local. - Verificación después de
descargar. - Protección ante borrados accidentales.

Nunca subir claves privadas, contraseñas ni credenciales OAuth junto a
los objetos cifrados.

## 8. CLI propuesta

Nombre del ejecutable: `securevault`.

Comandos previstos:

``` bash
securevault version
securevault doctor

securevault key generate
securevault key list
securevault key backup
securevault key import

securevault vault create MisFotos
securevault vault list
securevault vault inspect MisFotos

securevault encrypt ./foto.jpg
securevault encrypt ./MisDocumentos --mode identity
securevault encrypt ./MisDocumentos --mode password
securevault encrypt ./MisDocumentos --mode both

securevault decrypt ./foto.jpg.sv
securevault verify ./MisFotos
```

Los comandos exactos y sus flags se definirán en M05. Los ejemplos no
deben interpretarse como una API ya implementada.

Requisitos CLI: - Salida legible para humanos. - Opción de salida JSON
para automatización. - Códigos de salida estables y documentados. -
Errores sin información sensible. - Progreso en operaciones largas. -
Cancelación segura. - Contraseñas nunca en argumentos. - No sobrescribir
sin autorización explícita.

## 9. GUI propuesta

Tecnología elegida provisionalmente: Wails v3 + React + TypeScript.

Secciones: 1. Dashboard. 2. Encrypt. 3. Decrypt. 4. My Vaults. 5. Key
Manager. 6. Cloud Storage. 7. Settings.

Requisitos: - Selección de archivos y carpetas. - Drag and drop. -
Selección del modo de protección. - Indicador de progreso y
cancelación. - Mensajes de error comprensibles. - Confirmación antes de
operaciones destructivas. - Estado de claves y respaldos. - No mostrar
secretos en logs ni en pantallas de diagnóstico. - La GUI debe llamar a
servicios de aplicación compartidos; no duplicar lógica de negocio.

Antes de implementar, confirmar los requisitos de compilación de Wails
v3 para cada plataforma.

## 10. Seguridad y recuperación

Requisitos mínimos: - Cifrado autenticado mediante la biblioteca
seleccionada. - Procesamiento por streaming. - Archivos temporales y
publicación atómica del resultado cuando sea posible. - Protección
contra path traversal al restaurar carpetas. - Validación de entradas y
límites razonables. - Gestión segura de secretos. - Logs redactados. -
No borrar originales automáticamente. - No sobrescribir resultados
existentes sin autorización. - Copias de seguridad de identidades. -
Pruebas de recuperación desde otro equipo. - Pruebas de compatibilidad
entre sistemas operativos.

La pérdida de todas las identidades y contraseñas válidas implica
pérdida de acceso a los datos. La aplicación debe advertirlo de forma
explícita.

La modalidad `both` mejora la disponibilidad de recuperación, pero
también significa que cualquiera de las dos credenciales permite
descifrar. Debe explicarse al usuario.

No prometer borrado seguro de memoria en Go. Limitar la vida de secretos
y evitar copias innecesarias, documentando las limitaciones.

## 11. Roadmap

### M01 --- Project Foundation

-   Inicializar repositorio y módulo Go.
-   Fijar versión de Go y dependencias.
-   Definir paquetes y convenciones.
-   Definir errores de dominio.
-   Configurar pruebas y CI inicial.
-   Crear README y documentación de arquitectura.

**Criterio de aceptación:** el proyecto compila, las pruebas iniciales
pasan y la estructura está documentada.

### M02 --- Cryptographic Engine

-   Integrar age.
-   Generar y parsear identidades.
-   Implementar cifrado por identidad.
-   Implementar cifrado por contraseña.
-   Implementar múltiples destinatarios para modo dual.
-   Implementar descifrado.
-   Probar ambos caminos de recuperación.
-   Documentar formato y decisiones.

**Criterio de aceptación:** pruebas de ida y vuelta correctas para los
tres modos, incluyendo descifrado dual por cada credencial por separado.

### M03 --- File Processing

-   Cifrar archivos individuales.
-   Descifrar archivos individuales.
-   Streaming.
-   Archivos grandes.
-   Temporales y publicación segura.
-   Cancelación y errores.

**Criterio de aceptación:** archivos de distintos tipos se recuperan
byte por byte; los originales permanecen intactos.

### M04 --- Vault Management

-   Crear Vault.
-   Cifrar carpetas.
-   Manifiesto cifrado.
-   Restaurar estructura.
-   Verificar integridad.
-   Pruebas de rutas maliciosas y enlaces simbólicos.

**Criterio de aceptación:** restauración segura de estructuras de
carpetas y rechazo de rutas peligrosas.

### M05 --- CLI

-   Comandos y subcomandos.
-   Gestión de claves.
-   Operaciones de Vault.
-   Salida JSON y códigos de salida.
-   Progreso y cancelación.

**Criterio de aceptación:** todas las funciones principales pueden
ejecutarse sin GUI.

### M06 --- Desktop GUI

-   Integrar Wails.
-   Crear frontend React.
-   Dashboard.
-   Operaciones de cifrado y descifrado.
-   Key Manager.
-   Vaults y progreso.

**Criterio de aceptación:** la GUI ejecuta los mismos casos de uso que
la CLI.

### M07 --- Cloud Integration

-   Diseñar y validar adaptador.
-   Implementar proveedor inicial.
-   OAuth y almacenamiento seguro de tokens.
-   Subida y descarga.
-   Sincronización incremental.
-   Conflictos y reintentos.

**Criterio de aceptación:** subir y recuperar un Vault sin exponer
contenido ni secretos.

### M08 --- Production Release

-   Pruebas de seguridad y recuperación.
-   Pruebas de rendimiento.
-   Builds e instaladores.
-   Firma de aplicaciones.
-   Documentación de usuario.
-   Política de versiones del formato.

**Criterio de aceptación:** releases reproducibles y pruebas
documentadas en Windows, macOS y Linux.

## 12. Estrategia de pruebas

Como mínimo:

  Escenario                  Resultado esperado
  -------------------------- ----------------------------------
  Archivo JPG/PDF/MP4/RAW    Recuperación byte por byte
  Archivo de varios GB       Sin cargarlo completo en RAM
  Carpeta anidada            Restaurar estructura
  Contraseña incorrecta      Descifrado rechazado
  Identidad incorrecta       Descifrado rechazado
  Modo dual con identidad    Descifrado exitoso
  Modo dual con contraseña   Descifrado exitoso
  Archivo alterado           Verificación/descifrado falla
  Proceso interrumpido       No publicar resultado incompleto
  Destino existente          No sobrescribir por defecto
  Ruta `../` maliciosa       Rechazar extracción
  Restauración en otro SO    Resultado equivalente

Incluir fuzzing donde sea apropiado, pruebas de concurrencia y pruebas
de fallo de E/S.

## 13. Instrucciones para el agente de código

El agente debe trabajar como ingeniero de software responsable, no como
generador de código indiscriminado.

1.  Leer este documento completo antes de modificar archivos.
2.  Inspeccionar el repositorio y su estado actual.
3.  No asumir que una API existe: consultar documentación y código de la
    dependencia fijada.
4.  No inventar funciones de bibliotecas criptográficas.
5.  No implementar criptografía propia.
6.  Mantener el alcance de una fase por vez.
7.  Antes de modificar arquitectura, explicar la razón y el impacto.
8.  Escribir pruebas junto con cada funcionalidad.
9.  Ejecutar `gofmt`, `go vet` y `go test ./...` cuando correspondan.
10. No avanzar a la siguiente fase hasta que se cumplan los criterios de
    aceptación de la fase actual.
11. No introducir dependencias sin justificar su necesidad.
12. No dejar secretos, credenciales ni datos personales en fixtures,
    logs o commits.
13. Actualizar documentación cuando cambien contratos o decisiones.
14. Informar archivos creados/modificados, comandos ejecutados,
    resultados y pendientes.
15. Si una decisión criptográfica o de formato no está suficientemente
    especificada, detenerse y presentar alternativas en lugar de
    improvisar.

### Primer encargo del agente

Implementar exclusivamente **M01 --- Project Foundation**.

Antes de escribir código: - Inspeccionar el entorno y las versiones
disponibles de Go. - Proponer la estructura inicial. - Identificar
decisiones que deban confirmarse.

Después: - Crear el módulo y la estructura mínima. - Añadir convenciones
de errores y pruebas iniciales. - Crear README. - Ejecutar formato,
análisis y pruebas. - Entregar un resumen de resultados y bloqueos.

No implementar todavía cifrado, GUI ni nube.

## 14. Definición de éxito del producto

SecureVault se considerará una herramienta útil cuando el usuario pueda:

1.  Generar o importar una identidad.
2.  Definir una contraseña maestra.
3.  Cifrar archivos o carpetas usando identidad, contraseña o ambas.
4.  Guardar los resultados en almacenamiento local.
5.  Copiar los objetos cifrados a cualquier nube.
6.  Recuperarlos en otro equipo compatible.
7.  Descifrarlos con una de las credenciales habilitadas.
8.  Verificar que los datos recuperados son idénticos a los originales.

**Principio final:** la confidencialidad y la recuperación segura de los
datos tienen prioridad sobre la comodidad, la sincronización automática
y las funcionalidades visuales.
