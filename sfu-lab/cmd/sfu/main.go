package main

import (
	"flag"
	"log"
	"net/http"
	"os"

	"sfu-lab/internal/echo"
	"sfu-lab/internal/relay"
	"sfu-lab/internal/room"
	"sfu-lab/internal/roomauth"
	"sfu-lab/internal/rtc"
	"sfu-lab/internal/simulcast"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8090", "HTTP address (pages and signaling)")
	web := flag.String("web", "web", "directory with the browser pages")
	flag.Parse()

	auth, err := roomauth.New(os.Getenv("SFU_ROOM_SECRET"))
	if err != nil {
		log.Fatal(err)
	}
	if auth == nil {
		log.Print("SFU_ROOM_SECRET is not set: simulcast rooms are open, anyone who can reach this port can publish and watch")
	}

	mux := http.NewServeMux()
	files := http.FileServer(http.Dir(*web))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		files.ServeHTTP(w, r)
	}))

	api := rtc.NewAPI()
	legacy := func(h http.HandlerFunc) http.HandlerFunc {
		if auth == nil {
			return h
		}
		return func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "this learning endpoint is disabled while SFU_ROOM_SECRET is set", http.StatusForbidden)
		}
	}
	mux.HandleFunc("/offer", legacy(echo.OfferHandler(api)))
	mux.HandleFunc("/publish", legacy(relay.PublishHandler(api)))
	mux.HandleFunc("/subscribe", legacy(relay.SubscribeHandler(api)))
	mux.HandleFunc("/ws", legacy(room.WSHandler(api)))
	mux.HandleFunc("/simulcast", simulcast.PublishHandler(api, auth))
	mux.HandleFunc("/simulcast-sub", simulcast.SubscribeHandler(auth))
	mux.HandleFunc("/simulcast-select", simulcast.SelectHandler(auth))
	mux.HandleFunc("/simulcast-impair", simulcast.ImpairHandler(auth))
	mux.HandleFunc("/simulcast-sub-stats", simulcast.StatsHandler(auth))
	mux.HandleFunc("/simulcast-sub-series", simulcast.SeriesHandler(auth))
	mux.HandleFunc("/simulcast-room", simulcast.RoomHandler(auth))
	log.Printf("sfu-lab: open http://%s/echo.html", *addr)
	log.Fatal(http.ListenAndServe(*addr, mux))
}
