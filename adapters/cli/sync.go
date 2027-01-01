package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/1franky/secureVault/internal/application"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/syncer"
	"github.com/1franky/secureVault/internal/vault"
)

func syncs() (*syncer.Manager, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	return syncer.New(filepath.Join(dir, "SecureVault")), nil
}

func (a *app) syncCommand() *cobra.Command {
	cmd := a.group("sync", "Sincroniza un Vault entre varios equipos (experimental)")
	cmd.AddCommand(
		a.syncStartCommand(), a.syncJoinCommand(), a.syncRunCommand(), a.syncStatusCommand(),
		a.syncDeletedCommand(), a.syncRecoverCommand(), a.syncForgetCommand(), a.syncStopCommand(),
	)
	return cmd
}

// syncFlags son las opciones comunes a los comandos que sincronizan.
type syncFlags struct {
	credentials
	yes bool
}

func (f *syncFlags) add(cmd *cobra.Command) {
	f.openFlags(cmd)
	cmd.Flags().BoolVar(&f.yes, "yes", false, "acepta eliminaciones grandes sin preguntar")
}

// sync sincroniza un Vault abierto y muestra los avisos.
func (a *app) sync(ctx context.Context, m *syncer.Manager, j syncer.Job, v *vault.Vault, yes bool, opt syncer.Options) (syncer.Report, error) {
	opt.Confirm = func(d syncer.Deletions) error {
		if d.Local > 0 {
			a.note("Aquí se eliminaron %d archivos, que desaparecerán de los demás equipos.", d.Local)
		}
		if d.Received > 0 {
			a.note("Otro equipo eliminó %d archivos, que desaparecerán de este.", d.Received)
		}
		a.note("Se pueden recuperar durante 30 días con: securevault sync deleted")
		return a.confirm(ctx, yes, "¿Aplicar la eliminación?")
	}
	progressCtx, done := a.progress(ctx, 0)
	r, err := m.Run(progressCtx, j, v, opt)
	done()
	if errors.Is(err, domain.ErrSyncRestored) {
		err = fmt.Errorf("%w; para reunirlo con los demás equipos sin eliminar nada, usa: sync run --rejoin", err)
	}
	if err != nil {
		return r, err
	}
	for _, d := range r.Waiting {
		a.note("aviso: los cambios de %s aún no han llegado completos; se recibirán la próxima vez", printable(d))
	}
	for _, d := range r.Ignored {
		a.note("aviso: no se tuvo en cuenta %s: %s", printable(d.Device), printable(d.Reason))
	}
	for _, c := range r.Conflicts {
		a.note("conflicto: se conservaron las dos versiones; elimina la que sobre: %s", printable(c))
	}
	if r.PasswordChanged {
		a.note("aviso: la contraseña del Vault se cambió en otro equipo; desde ahora se abre con la nueva")
	}
	if r.PasswordConflict {
		a.note("aviso: la contraseña se cambió en dos equipos; en el que tenga la correcta usa: sync run --keep-password")
	}
	if r.NewIdentity {
		a.note("aviso: otro equipo usaba la identidad de sincronización de este, que ahora tiene una propia")
	}
	return r, nil
}

func syncText(r syncer.Report) string {
	return fmt.Sprintf("%d enviados, %d recibidos, %d eliminados, %d conflictos", r.Sent, r.Received, r.Deleted, len(r.Conflicts))
}

type syncResult struct {
	Vault  string `json:"vault"`
	Shared string `json:"shared"`
	syncer.Report
}

func (a *app) syncStartCommand() *cobra.Command {
	var f syncFlags
	var folder string
	cmd := a.command("start VAULT --folder CARPETA", "Empieza a sincronizar un Vault en este equipo", 1, 1, func(ctx context.Context, args []string) error {
		m, err := syncs()
		if err != nil {
			return err
		}
		v, err := a.openVault(ctx, f.credentials, args[0])
		if err != nil {
			return err
		}
		j, err := m.Start(ctx, args[0], folder)
		if err != nil {
			return err
		}
		r, err := a.sync(ctx, m, j, v, f.yes, syncer.Options{})
		if err != nil {
			return err
		}
		a.note("Es una función experimental y no sustituye a una copia: lo que elimines se elimina en todos los equipos.")
		a.note("En los demás equipos usa: securevault sync join %s --folder CARPETA", printable(strings.TrimSuffix(filepath.Base(j.Shared), syncer.SharedExt)))
		return a.print(syncResult{j.Vault, j.Shared, r}, "Sincronizado con %s: %s\n", printable(j.Shared), syncText(r))
	})
	f.add(cmd)
	return requiredFolder(cmd, &folder)
}

func requiredFolder(cmd *cobra.Command, folder *string) *cobra.Command {
	cmd.Flags().StringVar(folder, "folder", "", "carpeta de iCloud, Proton u otro servicio que comparten los equipos")
	_ = cmd.MarkFlagRequired("folder")
	return cmd
}

func (a *app) syncJoinCommand() *cobra.Command {
	var f syncFlags
	var folder, output string
	cmd := a.command("join NOMBRE --folder CARPETA", "Sincroniza en este equipo un Vault de otro", 1, 1, func(ctx context.Context, args []string) error {
		m, err := syncs()
		if err != nil {
			return err
		}
		shared, err := syncer.Shared(folder, args[0])
		if err != nil {
			return err
		}
		dst := output
		if dst == "" {
			dst = strings.TrimSuffix(filepath.Base(shared), syncer.SharedExt) + application.VaultExt
		}
		mode, err := syncer.SharedMode(shared)
		if err != nil {
			return err
		}
		id, password, err := a.open(ctx, f.credentials, mode)
		if err != nil {
			return err
		}
		j, v, err := m.Join(ctx, shared, dst, id, password)
		if err != nil {
			return err
		}
		r, err := a.sync(ctx, m, j, v, f.yes, syncer.Options{})
		if err != nil {
			return fmt.Errorf("el Vault está en %s; repite con sync run: %w", dst, err)
		}
		return a.print(syncResult{j.Vault, j.Shared, r}, "Sincronizado en %s: %s\n", printable(dst), syncText(r))
	})
	f.add(cmd)
	cmd.Flags().StringVarP(&output, "output", "o", "", "Vault de este equipo; si ya existe, debe ser una copia del mismo")
	return requiredFolder(cmd, &folder)
}

func (a *app) syncRunCommand() *cobra.Command {
	var f syncFlags
	var opt syncer.Options
	cmd := a.command("run [VAULT...]", "Sincroniza ahora los Vaults indicados, o todos", 0, -1, func(ctx context.Context, args []string) error {
		if (opt.Rejoin || opt.KeepPassword) && len(args) != 1 {
			return usageError{"--rejoin y --keep-password requieren indicar un solo Vault"}
		}
		m, err := syncs()
		if err != nil {
			return err
		}
		jobs, err := m.Jobs()
		if err != nil {
			return err
		}
		if len(args) > 0 {
			jobs = nil
			for _, dir := range args {
				j, err := m.Find(dir)
				if err != nil {
					return err
				}
				jobs = append(jobs, j)
			}
		}
		type item struct {
			syncResult
			Error string `json:"error,omitempty"`
		}
		list := []item{}
		var text strings.Builder
		var failures error
		for _, j := range jobs {
			if len(jobs) > 1 {
				a.note("%s", printable(j.Vault))
			}
			var r syncer.Report
			v, err := a.openVault(ctx, f.credentials, j.Vault)
			if err == nil {
				r, err = a.sync(ctx, m, j, v, f.yes, opt)
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			i, result := item{syncResult: syncResult{j.Vault, j.Shared, r}}, syncText(r)
			if err != nil {
				// Un fallo no impide sincronizar los demás.
				failures = errors.Join(failures, err)
				_, i.Error = classify(err)
				result = "no se sincronizó: " + printable(err.Error())
			}
			list = append(list, i)
			text.WriteString(printable(j.Vault) + ": " + result + "\n")
		}
		if len(list) == 0 {
			a.note("No se sincroniza ningún Vault")
		}
		if err := a.print(map[string]any{"vaults": list}, "%s", text.String()); err != nil {
			return err
		}
		return failures
	})
	f.add(cmd)
	cmd.Flags().BoolVar(&opt.Rejoin, "rejoin", false, "reúne un Vault recuperado de una copia, sin eliminar nada")
	cmd.Flags().BoolVar(&opt.KeepPassword, "keep-password", false, "usa en todos los equipos la contraseña de este")
	return cmd
}

// syncOpen abre un Vault que se sincroniza.
func (a *app) syncOpen(ctx context.Context, c credentials, dir string) (*syncer.Manager, syncer.Job, *vault.Vault, error) {
	m, err := syncs()
	if err != nil {
		return nil, syncer.Job{}, nil, err
	}
	j, err := m.Find(dir)
	if err != nil {
		return nil, j, nil, err
	}
	v, err := a.openVault(ctx, c, dir)
	return m, j, v, err
}

func (a *app) syncStatusCommand() *cobra.Command {
	var c credentials
	cmd := a.command("status [VAULT]", "Muestra los Vaults que se sincronizan o los equipos de uno", 0, 1, func(ctx context.Context, args []string) error {
		if len(args) == 0 {
			return a.syncList()
		}
		m, j, v, err := a.syncOpen(ctx, c, args[0])
		if err != nil {
			return err
		}
		s, err := m.Status(ctx, j, v)
		if err != nil {
			return err
		}
		var text strings.Builder
		states := map[string]string{"active": "activo", "retired": "dejó de sincronizar", "forgotten": "olvidado", "unreadable": "no se puede leer"}
		for _, d := range s.Devices {
			state := states[d.State]
			if d.Self {
				state = "este equipo"
			}
			updated := "-"
			if !d.Updated.IsZero() {
				updated = d.Updated.Local().Format("2006-01-02 15:04")
			}
			fmt.Fprintf(&text, "%s  %-16s  %s (%s)\n", d.ID[:8], updated, printable(d.Name), state)
		}
		for _, p := range s.Conflicts {
			fmt.Fprintf(&text, "conflicto: %s\n", printable(p))
		}
		if s.Pending {
			text.WriteString("Hay cambios de este equipo sin sincronizar\n")
		}
		return a.print(s, "%s", text.String())
	})
	c.openFlags(cmd)
	return cmd
}

func (a *app) syncList() error {
	m, err := syncs()
	if err != nil {
		return err
	}
	jobs, err := m.Jobs()
	if err != nil {
		return err
	}
	type item struct {
		Vault  string     `json:"vault"`
		Shared string     `json:"shared"`
		Time   *time.Time `json:"time"` // null si aún no ha terminado ninguna.
	}
	list := []item{}
	var text strings.Builder
	for _, j := range jobs {
		i, last := item{j.Vault, j.Shared, nil}, "sin sincronizar"
		if !j.Time.IsZero() {
			i.Time, last = &j.Time, j.Time.Local().Format("2006-01-02 15:04")
		}
		list = append(list, i)
		fmt.Fprintf(&text, "%s  %s  <->  %s\n", last, printable(j.Vault), printable(j.Shared))
	}
	if len(list) == 0 {
		a.note("No se sincroniza ningún Vault")
	}
	return a.print(map[string]any{"vaults": list}, "%s", text.String())
}

func (a *app) syncDeletedCommand() *cobra.Command {
	var c credentials
	cmd := a.command("deleted VAULT", "Muestra lo sustituido o eliminado que se puede recuperar", 1, 1, func(ctx context.Context, args []string) error {
		m, j, v, err := a.syncOpen(ctx, c, args[0])
		if err != nil {
			return err
		}
		found, err := m.Deleted(ctx, j, v)
		if err != nil {
			return err
		}
		type item struct {
			ID      string    `json:"id"`
			Path    string    `json:"path"`
			Size    int64     `json:"size"`
			Deleted time.Time `json:"deleted"`
		}
		list := []item{}
		var text strings.Builder
		for _, d := range found {
			list = append(list, item{d.Entry.Object, d.Entry.Path, d.Entry.Size, d.At})
			fmt.Fprintf(&text, "%s  %s  %10s  %s\n", d.Entry.Object[:8], d.At.Local().Format("2006-01-02 15:04"), size(d.Entry.Size), printable(d.Entry.Path))
		}
		if len(list) == 0 {
			a.note("No hay nada que recuperar")
		}
		return a.print(map[string]any{"deleted": list}, "%s", text.String())
	})
	c.openFlags(cmd)
	return cmd
}

func (a *app) syncRecoverCommand() *cobra.Command {
	var f syncFlags
	cmd := a.command("recover VAULT ID", "Recupera un archivo de sync deleted y sincroniza", 2, 2, func(ctx context.Context, args []string) error {
		m, j, v, err := a.syncOpen(ctx, f.credentials, args[0])
		if err != nil {
			return err
		}
		found, err := m.Deleted(ctx, j, v)
		if err != nil {
			return err
		}
		var object, path string
		for _, d := range found {
			if args[1] != "" && strings.HasPrefix(d.Entry.Object, args[1]) {
				if object != "" {
					return usageError{fmt.Sprintf("varios archivos empiezan por %q; escribe más letras", args[1])}
				}
				object, path = d.Entry.Object, d.Entry.Path
			}
		}
		if object == "" {
			return fmt.Errorf("%q: %w", args[1], domain.ErrEntryNotFound)
		}
		r, err := a.sync(ctx, m, j, v, f.yes, syncer.Options{Recover: object})
		if err != nil {
			return err
		}
		return a.print(map[string]any{"path": path, "report": r}, "Recuperado: %s\n", printable(path))
	})
	f.add(cmd)
	return cmd
}

func (a *app) syncForgetCommand() *cobra.Command {
	var c credentials
	cmd := a.command("forget VAULT EQUIPO", "Deja de conservar lo eliminado para un equipo que ya no usas", 2, 2, func(ctx context.Context, args []string) error {
		m, j, v, err := a.syncOpen(ctx, c, args[0])
		if err != nil {
			return err
		}
		d, err := m.Forget(ctx, j, v, args[1])
		if err != nil {
			return err
		}
		a.note("Ese equipo conserva la clave del Vault y lo que ya descargó. Si lo perdiste o te lo robaron, crea un Vault nuevo.")
		return a.print(d, "Equipo olvidado: %s\n", printable(d.Name))
	})
	c.openFlags(cmd)
	return cmd
}

func (a *app) syncStopCommand() *cobra.Command {
	var c credentials
	cmd := a.command("stop VAULT", "Deja de sincronizar y conserva el Vault de este equipo", 1, 1, func(ctx context.Context, args []string) error {
		m, err := syncs()
		if err != nil {
			return err
		}
		j, err := m.Find(args[0])
		if err != nil {
			return err
		}
		v, err := a.openVault(ctx, c, args[0])
		if err != nil && !errors.Is(err, domain.ErrNotVault) && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := m.Stop(ctx, j, v); err != nil {
			return err
		}
		return a.print(map[string]any{"vault": j.Vault, "shared": j.Shared}, "%s ya no se sincroniza; la carpeta compartida sigue en %s\n", printable(j.Vault), printable(j.Shared))
	})
	c.openFlags(cmd)
	return cmd
}
