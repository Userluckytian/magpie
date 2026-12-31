package cli

import (
	"context"
	"fmt"

	"github.com/yetone/magpie/internal/davsync"
)

const sidecarSyncUsage = `usage: magpie sidecar-sync [status|now|list|restore <plugin>]

  status                     whether sync is on, which sidecar plugins folder
                             is kept, and when the plugins were last put
  now                        put the sidecar plugins in the sync repository now
  list                       list the sidecar archives in the sync repository
  restore <plugin>           put the plugin's files from the sync repository back
                             in its folder; the files already there are kept
                             aside first (under magpie/sidecar-restore/)
  help                       this text

  Each plugin folder goes up as magpie/sidecars/<plugin>.magpie-sidecar in the
  same repository as the backup, sealed with the sync passphrase. It holds the
  plugin's provider.json, accounts and settings and its programs; browser
  profiles, caches, logs and old backups are left out.
`

func sidecarSyncCmd(args []string) error {
	for _, a := range args {
		if a == "--help" || a == "-h" || a == "help" {
			fmt.Print(sidecarSyncUsage)
			return nil
		}
	}
	verb := "status"
	if len(args) > 0 {
		verb = args[0]
	}
	switch verb {
	case "status":
		showSidecarSync(davsync.SidecarSyncStatus())
		return nil
	case "now":
		if err := davsync.SyncSidecarsNow(context.Background()); err != nil {
			return fmt.Errorf("couldn't sync sidecar plugins: %w", err)
		}
		showSidecarSync(davsync.SidecarSyncStatus())
		return nil
	case "list":
		remotes, err := davsync.ListSidecars(context.Background())
		if err != nil {
			return err
		}
		if len(remotes) == 0 {
			fmt.Println("no sidecar plugins in the sync repository")
			return nil
		}
		for _, r := range remotes {
			fmt.Printf("  %-16s %s\n", r.ID, r.Version)
		}
		return nil
	case "restore":
		if len(args) != 2 {
			return fmt.Errorf("usage: magpie sidecar-sync restore <plugin>")
		}
		res, err := davsync.RestoreSidecar(context.Background(), args[1])
		if err != nil {
			return err
		}
		fmt.Printf("restored %d files of %s into %s\n", res.Files, res.Plugin, res.Dir)
		if res.BackedUp > 0 {
			fmt.Printf("the %d files it replaced are kept in %s\n", res.BackedUp, res.BackupDir)
		}
		fmt.Println("start the plugin from magpie's Sidecar list to use it.")
		return nil
	default:
		return fmt.Errorf("unknown sidecar-sync command %q\n\n%s", args[0], sidecarSyncUsage)
	}
}

func showSidecarSync(info davsync.SidecarSyncInfo) {
	if !info.SyncOn {
		fmt.Println("sync is off: magpie github on github://<owner>/<repo> turns it on")
	} else {
		fmt.Printf("sync %s\n", info.URL)
	}
	if info.Dir == "" {
		fmt.Println("no sidecar plugins folder is set in magpie (sidecar.json)")
		return
	}
	fmt.Printf("sidecar plugins folder: %s (%d plugins)\n", info.Dir, info.Plugins)
	if info.At.IsZero() && len(info.Sent) == 0 {
		fmt.Println("sidecar plugins have not been synced yet")
		return
	}
	if !info.At.IsZero() {
		fmt.Printf("sidecar plugins synced at %s\n", info.At.Local().Format("2006-01-02 15:04"))
	}
	if info.Error != "" {
		fmt.Printf("last sidecar sync error: %s\n", info.Error)
	}
	for _, s := range info.Sent {
		at := ""
		if !s.At.IsZero() {
			at = s.At.Local().Format("01-02 15:04")
		}
		fmt.Printf("  %-16s %d files  %s  %s\n", s.ID, s.Files, sizeText(s.Size), at)
	}
}
