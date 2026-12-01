package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"sfu-lab/internal/roomauth"
)

func main() {
	role := flag.String("role", "pub", "pub (publisher) or sub (viewer)")
	room := flag.String("room", "default", "room name")
	user := flag.String("user", "", "publisher user name (pub only)")
	ttl := flag.Duration("ttl", time.Hour, "token lifetime")
	flag.Parse()

	a, err := roomauth.New(os.Getenv("SFU_ROOM_SECRET"))
	if err != nil || a == nil {
		fmt.Fprintln(os.Stderr, "set SFU_ROOM_SECRET (at least 16 characters) in the environment")
		os.Exit(2)
	}
	if *role != roomauth.RolePublish && *role != roomauth.RoleSubscribe {
		fmt.Fprintln(os.Stderr, "role must be pub or sub")
		os.Exit(2)
	}
	if *role == roomauth.RolePublish && *user == "" {
		fmt.Fprintln(os.Stderr, "publisher tokens need -user")
		os.Exit(2)
	}
	if *role == roomauth.RoleSubscribe {
		*user = ""
	}
	fmt.Println(a.Sign(*role, *room, *user, *ttl))
}
