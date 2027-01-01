# Sincronización entre equipos

> **Experimental.** Funciona desde la terminal con carpetas sincronizadas. Faltan la
> aplicación de escritorio y Google Drive. Ten una copia aparte de lo que no quieras perder.

## Resumen

Cada equipo tiene su propio Vault y trabaja sin conexión. Todos comparten una carpeta (de
iCloud, Proton u otra) o Google Drive, donde publican sus cambios ya cifrados y leen los de
los demás.

- **Si dos equipos cambian el mismo archivo, se conservan las dos versiones.**
- **Que falte un archivo nunca significa que se eliminó.** Las eliminaciones se registran.
- **Las eliminaciones se pueden deshacer durante 30 días**, y las masivas se confirman.
- El formato del Vault no cambia y no se añade criptografía nueva.

## Decisiones tomadas

| # | Pregunta | Decisión |
|---|---|---|
| 1 | ¿Cuándo se sincroniza? Hace falta la clave del Vault | Con identidad, mientras la aplicación esté abierta. Solo con contraseña, mientras el Vault esté abierto: no se guarda la contraseña |
| 2 | ¿Cuándo pedir confirmación por una eliminación grande? | Si afecta a más de 20 archivos o a más de la mitad del Vault |
| 3 | ¿Cuánto tiempo se puede recuperar lo eliminado? | 30 días. Ocupa espacio en la nube durante ese plazo |
| 4 | ¿El cambio de contraseña llega a los demás equipos? | Sí, con un aviso. Si se cambió en dos a la vez, cada uno conserva la suya y se pide elegir |
| 5 | ¿Se acepta un formato nuevo para la carpeta compartida? | Sí. Es independiente del formato de Vault, con versión propia |
| 6 | ¿Por dónde empezar? | Por las carpetas (iCloud), como función experimental. Google Drive después |

## Por qué no basta con lo que hay

- **Abrir el mismo Vault desde iCloud en dos equipos.** Ambos reescriben `manifest.sv`.
  iCloud conserva uno y los cambios del otro dejan de verse.
- **Copia automática en los dos sentidos.** La copia tiene un solo manifiesto. Entre leerlo
  y escribirlo, otro equipo puede cambiarlo, y una carpeta sincronizada no permite evitarlo.
- **Que gane el cambio más reciente.** Pierde el otro cambio y depende de que los relojes
  sean correctos.

## Carpeta compartida

```text
MisFotos.svsync/
├── objects/<id>.sv          Archivos cifrados; nunca se modifican
└── devices/<equipo>/
    ├── state.sv             Lo que ese equipo conoce, cifrado para la clave del Vault
    └── keys/                Clave del Vault protegida, como en un Vault normal
```

**Cada equipo escribe solo en su carpeta de `devices`.** Así, dos equipos nunca escriben el
mismo archivo y el servicio no tiene conflictos que resolver. Los objetos tienen nombres
aleatorios y no cambian.

`state.sv` se cifra igual que el manifiesto. Contiene la versión del formato, los
identificadores del Vault y del equipo, el nombre del equipo, un número de publicación que
siempre crece y las versiones de cada ruta. El equipo que lo lee comprueba que los
identificadores coincidan con el lugar donde está.

Lo que recuerda cada equipo está en la carpeta de configuración, en `SecureVault/sync`,
también cifrado. Ahí solo quedan sin cifrar las rutas del Vault y de la carpeta compartida.

**No es un Vault normal ni sustituye a una copia.** Un error o una eliminación se propagan a
todos los equipos. Se recomienda mantener además una copia en otro sitio.

## Regla de fusión

Cada versión de un archivo lleva una marca única: el equipo que la creó y su número. Para
cada ruta se guardan las versiones vigentes y qué marcas se han visto ya.

Al leer el estado de otro equipo, una versión se conserva si la tienen ambos o si el que no
la tiene **nunca la había visto**. Si la había visto y ya no la tiene, es que la sustituyó o
la eliminó. Esa es la diferencia entre «eliminado» y «todavía no ha llegado».

| Equipo A | Equipo B | Resultado |
|---|---|---|
| Cambia un archivo | No lo toca | El cambio de A |
| Elimina un archivo | No lo toca | Eliminado, recuperable durante 30 días |
| Cambia un archivo | Cambia el mismo | Las dos versiones |
| Elimina un archivo | Lo cambia | Se conserva el cambio de B |
| Elimina una carpeta | Añade algo dentro | Queda la carpeta solo con lo añadido |
| Añade un archivo | Añade otro igual | Uno solo |

Con dos versiones, la más reciente conserva el nombre y la otra aparece como
`informe (conflicto de Portátil 2026-12-31).pdf`. La fecha solo decide el nombre: un reloj
equivocado no hace perder nada. El conflicto se resuelve eliminando la que sobre; si se
elimina la principal, la otra recupera el nombre original.

Los nombres se calculan a partir de las versiones y no se guardan, para que todos los equipos
muestren lo mismo. También se tratan como conflicto los nombres que solo se distinguen por
mayúsculas o por la forma de codificar los acentos. En las carpetas se reúne el contenido
bajo un solo nombre. Si uno añade un archivo y otro una carpeta con el mismo nombre, lo
conserva la carpeta.

Dos archivos con el mismo contenido y el mismo nombre se muestran como uno solo, y un objeto
que figura en dos rutas se muestra una vez. Así, unirse con una copia que ya contiene
conflictos no los duplica.

### Comprobación

La regla se probó con un modelo que simula de 2 a 4 equipos con cambios, eliminaciones,
lecturas atrasadas, relojes incorrectos y equipos restaurados de un respaldo:

| Regla | Ensayos | No coinciden | Pierden datos | Reaparece lo eliminado |
|---|---|---|---|---|
| La propuesta | 82 019 | 0 | 0 | 0 |
| La propuesta, restaurando equipos | 237 954 | 0 | 0 | 0 |
| Igual, sin renovar la identidad del equipo | 83 176 | 0 | 9 573 | 3 766 |
| Un contador por equipo y una copia de la versión perdedora | 50 500 | 44 | 37 | No medido |

La última era la idea inicial y se descartó por este resultado. Esa tabla comprueba la
regla, no el programa. El motor tiene su propia simulación, que además añade carpetas,
nombres que se confunden y contenidos iguales. Se ejecuta con las demás pruebas, y se pueden
pedir más ensayos:

```bash
go test ./internal/replica -args -trials 200000 -seed 1
go test ./internal/syncer -args -trials 200 -seed 1
```

La segunda usa Vaults reales, carpetas que llegan a medias y cortes al azar.

## Cómo sincroniza un equipo

1. Compara su Vault con lo último que sincronizó para encontrar los cambios locales. Lo que
   se volvió a añadir con el mismo contenido no cuenta como cambio.
2. Lee los estados de los demás equipos y los fusiona. Si a uno le falta algún objeto, lo
   deja para la próxima vez.
3. Sube los objetos nuevos.
4. Descarga los que necesita y comprueba su contenido con la suma SHA-256 del estado.
5. Guarda el estado nuevo como pendiente, junto con el anterior.
6. Reemplaza el manifiesto local de una vez, con el Vault bloqueado, y confirma el estado.
7. Publica las claves protegidas y, al final, `state.sv`. Si nada cambió, no escribe.

Todos los pasos se pueden repetir. Si se interrumpe entre el 5 y el 6, la siguiente vez el
manifiesto indica cuál de los dos estados vale. Compararlo solo con el anterior haría pasar
por cambios locales lo que se acababa de recibir.

## Protección de los datos

| Situación | Qué ocurre |
|---|---|
| Faltan archivos en la carpeta compartida | Se espera; no se elimina nada |
| La carpeta compartida desaparece o está vacía | Se detiene y avisa |
| Eliminación grande, local o recibida | Pide confirmación antes de aplicarla o publicarla |
| Un estado está dañado | Se ignora ese equipo y se avisa |
| Reaparece un estado más antiguo de otro equipo | Se rechaza y se avisa |
| Se repuso el Vault local desde un respaldo | Se detecta porque su manifiesto ya se había visto. Se pregunta, para no interpretar lo que falta como eliminado |
| Se restauró o clonó un equipo completo | Su estado publicado no es el que recuerda: toma una identidad nueva y conserva el anterior. Los archivos se reconocen por su objeto, así que dos clones que cambian lo mismo a la vez no se pisan |

**Eliminados recientemente.** Los objetos permanecen en la carpeta compartida hasta que
ningún equipo los use y pasen 30 días. Mientras tanto se pueden recuperar desde la aplicación
o los comandos. Un equipo que no se conecta retiene sus objetos hasta que se quita de la
lista.

## Seguridad

- **Qué puede ver el servicio:** el nombre del Vault, cuántos equipos hay, cuándo se conecta
  cada uno, y el número y tamaño aproximado de los archivos. No ve nombres de archivos ni de
  equipos.
- **Estados antiguos:** un equipo detecta si se repone un estado anterior al que ya vio. Uno
  que se conecta por primera vez no puede saberlo.
- **Quitar un equipo no le retira el acceso.** Conserva la clave del Vault y lo que ya
  descargó. Si se pierde o lo roban, hay que crear un Vault nuevo.
- **Cambiar la contraseña tampoco invalida copias anteriores**, igual que ahora.
- **Autoría:** quien tenga la clave del Vault puede publicar como cualquiera de los equipos.
  Está pensado para los equipos de una persona, no para compartir con otras.
- El estado local se guarda cifrado para la clave del Vault.

## Uso

Hacen falta una carpeta que ya sincronicen todos los equipos (`securevault cloud folders`
muestra las de iCloud y Proton) y las credenciales del Vault en cada uno. Si se abre con
identidad, impórtala antes con `key import`.

```bash
securevault sync start MisFotos.svault --folder CARPETA   # En el primer equipo
securevault sync join MisFotos --folder CARPETA           # En los demás; crea MisFotos.svault
securevault sync run                                      # Envía y recibe los cambios
```

Usa el Vault de cada equipo con normalidad y ejecuta `sync run` antes y después de trabajar.
**No guardes el Vault de trabajo dentro de la carpeta sincronizada**: en ella solo debe estar
`MisFotos.svsync`, que no se abre ni se modifica a mano. Si lo tienes abierto en la
aplicación, ciérralo y vuelve a abrirlo después de sincronizar para ver lo recibido.

| Situación | Qué hacer |
|---|---|
| Hay un conflicto | Compara las dos versiones y elimina la que sobre con `vault remove` |
| Eliminaste algo por error | `sync deleted MisFotos.svault` y `sync recover MisFotos.svault ID` |
| Los cambios de un equipo aún no han llegado | Espera a que el servicio termine y repite `sync run` |
| El Vault parece recuperado de una copia anterior | `sync run MisFotos.svault --rejoin`: reúne todo sin eliminar nada |
| La contraseña se cambió en dos equipos | `sync run MisFotos.svault --keep-password` en el que tenga la correcta |
| Ya no usas un equipo | `sync stop` en él. Si no lo tienes, `sync status` y `sync forget MisFotos.svault EQUIPO` |
| Moviste el Vault | `sync stop` con la ruta anterior y `sync join` con `-o` y la nueva |
| Ya no quieres sincronizar | `sync stop` en todos y después elimina la carpeta `.svsync` |

`join` también acepta con `-o` un Vault recuperado antes de una copia. Lo que coincida se
une, y lo que difiera se conserva como conflicto.

## Límites

- Por ahora solo sincroniza al ejecutar `sync run`, que se puede programar en el sistema.
- Probado en macOS con iCloud Drive real, simulando los dos equipos en uno. Faltan Proton
  Drive, iCloud para Windows y dos equipos físicos.
- Un reloj muy adelantado puede acortar el plazo para recuperar lo eliminado.
- Un cambio en un archivo lo vuelve a subir completo.
- Mover o cambiar el nombre equivale a eliminar y añadir.
- El registro de eliminaciones no se borra; ocupa poco, pero crece.
- La carpeta compartida ocupa aproximadamente lo mismo que el Vault, además de lo eliminado
  recientemente.

## Fases

Cada una tendría su propio PR y se probaría antes de seguir:

1. **Motor de fusión**, sin nube, con pruebas aleatorias como las del modelo. Hecho.
2. **Carpetas y comandos**, con interrupciones en cada paso e iCloud real. Hecho.
3. **Aplicación:** estado, conflictos, confirmaciones y eliminados recientemente.
4. **Google Drive.**

Seguirá como experimental hasta probarla con dos equipos reales. Antes de usarla con
datos importantes conviene tener una copia aparte.
