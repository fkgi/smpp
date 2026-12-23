package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/fkgi/smpp"
	"github.com/fkgi/smpp/dictionary"
)

var binds []*smpp.Bind

func getDurationEnv(n string, d time.Duration) time.Duration {
	if s := os.Getenv(n); s == "" {
		return d
	} else if t, e := strconv.Atoi(s); e != nil {
		log.Printf("[INFO] parameter %s is invalid, set to default %d",
			n, d/time.Second)
		return d
	} else {
		return time.Second * time.Duration(t)
	}
}

func getEnumEnv(n string, d ...string) string {
	if s := os.Getenv(n); s == "" {
		return d[0]
	} else {
		for _, t := range d {
			if s == t {
				return t
			}
		}
		log.Printf("[INFO] parameter %s is invalid, set to default %s",
			s, d[0])
		return d[0]
	}
}

func main() {
	log.Println("[INFO]", "booting Round-Robin debugger for SMPP...")

	if dicData, e := dictionary.LoadDictionary(nil); e != nil {
		log.Fatalln("[ERROR]", "failed to read dictionary file:", e)
	} else {
		buf := new(strings.Builder)
		fmt.Fprint(buf, "supported parameter:")
		for _, p := range dicData.P {
			fmt.Fprintf(buf, " %s(%s/%s),", p.N, p.I, p.T)
		}
		log.Println("[INFO]", buf)
	}

	smpp.DefaultAlphabetIsGSM = getEnumEnv("DEFAULT_ALPHABET", "ascii", "gsm7bit") == "gsm7bit"
	smpp.Expire = getDurationEnv("TIMEOUT", smpp.Expire)
	smpp.KeepAlive = getDurationEnv("ENQUIRE_INTERVAL", smpp.KeepAlive)
	if smpp.ID = os.Getenv("SYSTEM_ID"); smpp.ID != "" {
	} else if h, e := os.Hostname(); e == nil {
		smpp.ID = h
	} else {
		smpp.ID = "roundrobin"
	}

	if getEnumEnv("VERBOSE", "no", "yes") == "no" {
		smpp.TraceRxMessage = func(id smpp.CommandID, st smpp.StatusCode, seq uint32, body []byte, e error) {
			if e != nil {
				traceMessage("Rx", id, st, seq, body, e)
			} else if id != 0 {
				count(id, st, true)
			}
		}
		smpp.TraceTxMessage = func(id smpp.CommandID, st smpp.StatusCode, seq uint32, body []byte, e error) {
			if e != nil {
				traceMessage("Tx", id, st, seq, body, e)
			} else if id != 0 {
				count(id, st, false)
			}
		}
		dictionary.TraceTxHttpRequest = func(_ string, _ []byte, _ int, _ []byte, err error) {
			if err != nil {
				log.Printf("[INFO] Tx HTTP request handling failed: %v", err)
			}
		}
		dictionary.TraceRxHttpRequest = func(_ string, _ []byte, _ int, _ []byte, err error) {
			if err != nil {
				log.Printf("[INFO] Rx HTTP request handling failed: %v", err)
			}
		}
	}

	if a, e := net.ResolveTCPAddr("tcp", os.Getenv("LOCALAPI_ADDR")); e != nil {
		log.Fatalln("[ERROR]", "invalid HTTP local address:", e)
	} else {
		http.HandleFunc("GET /metrics", metricsHandler)
		http.HandleFunc("POST /smppmsg/v1/data", func(w http.ResponseWriter, r *http.Request) {
			handleHTTP(w, r, &smpp.DataSM{})
		})
		http.HandleFunc("POST /smppmsg/v1/submit", func(w http.ResponseWriter, r *http.Request) {
			handleHTTP(w, r, &smpp.SubmitSM{})
		})
		http.HandleFunc("POST /smppmsg/v1/deliver", func(w http.ResponseWriter, r *http.Request) {
			handleHTTP(w, r, &smpp.DeliverSM{})
		})

		frontend := a.String()
		log.Println("[INFO]", "listening HTTP...\n | local port:", frontend)
		go func() {
			if e := http.ListenAndServe(frontend, nil); e != nil {
				log.Fatalln("[ERROR]", "failed to listen HTTP:", e)
			}
		}()
	}

	if dictionary.Backend = os.Getenv("BACKENDAPI_ADDR"); dictionary.Backend != "" {
		dictionary.Backend = "http://" + dictionary.Backend
		if _, e := url.Parse(dictionary.Backend); e != nil {
			log.Fatalln("[ERROR]", "invalid HTTP backend host:", e)
		} else {
			log.Println("[INFO]", "HTTP backend:", dictionary.Backend)
			smpp.RequestHandler = dictionary.HandleSMPP
		}
	}

	if os.Getenv("MODE") == "svr" {
		startServer()
	} else {
		startClient()
	}

	for w := true; w; {
		w = false
		for _, b := range binds {
			if b != nil {
				w = true
				time.Sleep(time.Millisecond * 100)
			}
		}
	}

	dictionary.Client.CloseIdleConnections()
	log.Println("[INFO]", "server stopped")
}

func handleHTTP(w http.ResponseWriter, r *http.Request, req smpp.PDU) {
	if len(binds) > 0 {
		offset := rand.Intn(len(binds))
		if binds[offset] != nil && binds[offset].IsActive() {
			dictionary.HandleHTTP(w, r, req, binds[offset])
			return
		}

		for i := offset + 1; i < len(binds); i++ {
			if binds[i] != nil && binds[i].IsActive() {
				dictionary.HandleHTTP(w, r, req, binds[i])
				return
			}
		}
		for i := range offset {
			if binds[i] != nil && binds[i].IsActive() {
				dictionary.HandleHTTP(w, r, req, binds[i])
				return
			}
		}
	}

	data, _ := json.Marshal(struct {
		T string `json:"title"`
		D string `json:"detail"`
	}{T: "failed to send request", D: "no SMPP connection is available"})

	w.Header().Add("Content-Type", "application/problem+json")
	w.WriteHeader(http.StatusInternalServerError)
	w.Write(data)
}
