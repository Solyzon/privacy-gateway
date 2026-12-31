// Commandes update et uninstall, et vérification quotidienne lancée par le service.
package main

import (
	"context"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/service"
)

const newerExists = 10

func fail(err error) int {
	fmt.Fprintln(os.Stderr, "privacy-gateway: "+err.Error())
	return 1
}

func update(svc service.Service, args []string) int {
	fs := flag.NewFlagSet("update", flag.ExitOnError)
	check := fs.Bool("check", false, "ne rien changer : code 0 à jour, 10 version plus récente, 1 erreur")
	auto := fs.String("auto", "", "on ou off : mise à jour quotidienne par le service")
	unattended := fs.Bool("unattended", false, "lancée par le service")
	fs.Parse(args)
	switch *auto {
	case "on", "off":
		if err := svc.SetAutoUpdate(*auto == "on"); err != nil {
			return fail(err)
		}
		fmt.Println("mise à jour automatique : " + *auto)
		if by := svc.ManagedBy(); by != "" {
			fmt.Println("conduite par " + by + ", qui décide des mises à jour")
		}
		return 0
	case "":
	default:
		return fail(fmt.Errorf("--auto=%s : on ou off attendu", *auto))
	}
	mode := service.UpdateApply
	switch {
	case *check:
		mode = service.UpdateCheck
	case *unattended:
		mode = service.UpdateUnattended
	}
	got, err := svc.Updater(version).Run(context.Background(), mode)
	switch {
	case err != nil:
		return fail(err)
	case got.Latest == "":
	case !got.Due:
		fmt.Println("à jour : " + got.Current)
	case *check:
		fmt.Printf("version %s disponible, %s en place\n", got.Latest, got.Current)
		return newerExists
	default:
		fmt.Printf("mise à jour faite : %s vers %s\n", got.Current, got.Latest)
	}
	return 0
}

func uninstall(svc service.Service, args []string) int {
	fs := flag.NewFlagSet("uninstall", flag.ExitOnError)
	purge := fs.Bool("purge", false, "effacer aussi la clé, les tables, les journaux et le dossier d'état")
	fs.Parse(args)
	if !*purge {
		if err := svc.Uninstall(); err != nil {
			return fail(err)
		}
		fmt.Println("désinstallé, Claude Code et Codex parlent de nouveau directement à leur fournisseur")
		return 0
	}
	left, err := svc.Purge()
	if err != nil {
		return fail(err)
	}
	if len(left) == 0 {
		fmt.Println("désinstallé et effacé, il ne reste rien")
		return 0
	}
	fmt.Println("désinstallé, il reste :")
	for _, item := range left {
		fmt.Println("  " + item)
	}
	return 1
}

func dailyUpdate(ctx context.Context, svc service.Service) {
	wait := time.Minute + rand.N(time.Hour)
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = time.Hour
		if !svc.UpdateDue() {
			continue
		}
		if err := svc.SpawnUpdate(); err != nil {
			fmt.Fprintln(os.Stderr, "mise à jour :", err)
		}
	}
}
