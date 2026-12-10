// Command panel-root is the root service: the only part of the panel that changes the system.
package main

import (
	"flag"
	"log"
	"os/user"
	"strconv"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/rootservice"
)

func main() {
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
	log.Printf("listening on %s for requests from %q (uid %d)", *socketPath, rootapi.WebUser, webUid)
	server := rootservice.NewServer(uint32(webUid), rootservice.Host{}, log.Default())
	log.Fatal(server.Serve(listener))
}
