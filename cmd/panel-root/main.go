// Command panel-root is the root service: the only part of the panel that changes the system.
// Started with the one argument "account-work" it is the copy of itself that the root service
// runs as an account, for the work inside that account's home folder; with "home-work" it is the
// copy of a home operation, the work of the file manager; with "deploy-work <username>" it is the
// program of that account's deploy unit; with "apply-update" it is the program of the update
// unit; and with "version" it prints its version, build moment and deploy number.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/user"
	"strconv"

	"serverpanel/internal/accountwork"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/rootservice"
	"serverpanel/internal/version"
)

// versionArgument prints the line build.sh compares with a release's sums file.
const versionArgument = "version"

func main() {
	if len(os.Args) == 2 && os.Args[1] == rootservice.AccountWorkArgument {
		if err := rootservice.RunAccountWork(os.Stdin, os.Stdout); err != nil {
			log.Fatalf("account work: %v", err)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == rootservice.HomeWorkArgument {
		if err := accountwork.Run(os.Stdin, os.Stdout); err != nil {
			log.Fatalf("home work: %v", err)
		}
		return
	}
	if len(os.Args) == 3 && os.Args[1] == rootservice.DeployWorkArgument {
		if err := rootservice.RunDeployWork(os.Args[2], os.Stdout); err != nil {
			log.Fatalf("deploy work: %v", err)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == rootservice.ApplyUpdateArgument {
		if err := rootservice.RunApplyUpdate(rootapi.SocketPath); err != nil {
			log.Fatalf("apply update: %v", err)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == versionArgument {
		fmt.Println(version.Line())
		return
	}
	socketPath := flag.String("socket", rootapi.SocketPath, "path of the Unix socket to listen on")
	flag.Parse()

	webUser, err := user.Lookup(rootapi.WebUser)
	if err != nil {
		log.Fatalf("the system user %q, the only one panel-root takes requests from, was not found: %v", rootapi.WebUser, err)
	}
	webUid, err := strconv.ParseUint(webUser.Uid, 10, 32)
	if err != nil {
		log.Fatalf("the uid of the system user %q is not a number: %v", rootapi.WebUser, err)
	}
	webGid, err := strconv.Atoi(webUser.Gid)
	if err != nil {
		log.Fatalf("the gid of the system user %q is not a number: %v", rootapi.WebUser, err)
	}

	listener, err := rootservice.Listen(*socketPath, webGid)
	if err != nil {
		log.Fatalf("cannot listen: %v", err)
	}
	log.Printf("panel-root %s listening on %s for requests from %q (uid %d)", version.Number, *socketPath, rootapi.WebUser, webUid)
	server := rootservice.NewServer(uint32(webUid), rootservice.Host{}, log.Default())
	server.SweepCertificateStore()
	log.Fatal(server.Serve(listener))
}
