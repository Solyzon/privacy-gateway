// Commande menubar : l'icône de la barre des menus du Mac.
package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/Solyzon/privacy-gateway/internal/service"
)

func menubar(svc service.Service, args []string) error {
	var done service.MenuBar
	var err error
	switch {
	case len(args) == 1 && args[0] == "remove":
		if err = svc.RemoveMenuBar(); err == nil {
			fmt.Println("icône de la barre des menus retirée")
		}
		return err
	case len(args) == 1 && args[0] == "install":
		done, err = svc.Updater(version).MenuBar(context.Background())
	case len(args) == 2 && args[0] == "install":
		done, err = svc.InstallMenuBar(args[1])
	default:
		return errors.New("menubar install [zip] | menubar remove")
	}
	if err != nil {
		return err
	}
	switch done {
	case service.MenuBarRunning:
		fmt.Println("icône de la barre des menus installée")
	case service.MenuBarAtLogin:
		fmt.Println("icône de la barre des menus posée, affichée à la prochaine ouverture de session")
	default:
		fmt.Println("icône de la barre des menus déjà en place")
	}
	return nil
}
