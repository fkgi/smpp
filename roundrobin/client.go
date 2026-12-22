package main

import (
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/fkgi/smpp"
	"github.com/fkgi/teldata"
)

var dsts []*net.TCPAddr

func startClient() {
	info := smpp.BindInfo{
		Password:   os.Getenv("PASSWORD"),
		SystemType: os.Getenv("TYPE")}
	switch os.Getenv("MODE") {
	case "tx":
		info.BindType = smpp.TxBind
	case "rx":
		info.BindType = smpp.RxBind
	case "trx":
		info.BindType = smpp.TRxBind
	default:
		log.Fatalln("[ERROR]", "invalid mode")
	}

	if a := strings.SplitN(os.Getenv("ADDRESS"), ":", 3); len(a) != 3 {
		log.Fatalln("[ERROR]", "invalid ESME address format")
	} else if t, e := strconv.Atoi(a[0]); e != nil {
		log.Fatalln("[ERROR]", "invalid TON in ESME address:", e)
	} else if n, e := strconv.Atoi(a[1]); e != nil {
		log.Fatalln("[ERROR]", "invalid NPI in ESME address:", e)
	} else {
		info.AddressRange = a[2]
		info.TypeOfNumber = teldata.NatureOfAddress(t)
		info.NumberingPlan = teldata.NumberingPlan(n)
	}

	var localAddr *net.TCPAddr = nil
	if a := os.Getenv("LOCAL_ADDR"); a != "" {
		_, _, e := net.SplitHostPort(a)
		if e != nil {
			a = a + ":0"
		}
		if localAddr, e = net.ResolveTCPAddr("tcp", a); e != nil {
			log.Fatalln("[ERROR]", "invalid local address:", e)
		}
	}

	dsts = []*net.TCPAddr{}
	for i := range 10 {
		a := os.Getenv(fmt.Sprintf("PEER_ADDR%d", i))
		if a == "" {
			continue
		}
		if _, _, e := net.SplitHostPort(a); e != nil {
			a = a + ":2775"
		}
		if a, e := net.ResolveTCPAddr("tcp", a); e != nil {
			log.Fatalln("[ERROR]", "invalid destination address", e)
		} else {
			dsts = append(dsts, a)
		}
	}

	binds = make([]*smpp.Bind, len(dsts))

	closer := make(chan map[*net.TCPAddr]func(), 1)
	closer <- map[*net.TCPAddr]func(){}
	for i := range dsts {
		go func(i int) {
			for {
				if cl := <-closer; cl == nil {
					closer <- cl
					break
				} else {
					closer <- cl
				}

				log.Println("[INFO]", "bind", i, ": connecting SMPP", info.BindType, "bind to", dsts[i])
				var c net.Conn
				var e error
				if c, e = net.DialTCP("tcp", localAddr, dsts[i]); e != nil {
					binds[i] = nil
					log.Println("[ERROR]", "bind", i, ": closed, error=", e)
					if o, ok := e.(*net.OpError); !ok || !o.Timeout() {
						time.Sleep(time.Second * 30)
					}
					continue
				}
				if os.Getenv("TLS") == "yes" {
					c = tls.Client(c, &tls.Config{InsecureSkipVerify: true})
				}

				if cl := <-closer; cl != nil {
					binds[i] = &smpp.Bind{BindInfo: info}
					cl[dsts[i]] = binds[i].Close
					closer <- cl
				} else {
					closer <- cl
					break
				}

				log.Println("[INFO]", "bind", i, ": closed, error=", binds[i].DialAndServe(c))
				binds[i] = nil

				if cl := <-closer; cl != nil {
					delete(cl, dsts[i])
					closer <- cl
				} else {
					closer <- cl
					break
				}
				time.Sleep(time.Second * 30)
			}
		}(i)
	}

	sigc := make(chan os.Signal, 1)
	signal.Notify(sigc, syscall.SIGINT, syscall.SIGTERM, os.Interrupt)
	<-sigc

	log.Println("[INFO]", "interrupted, closing binds")
	time.AfterFunc(time.Second*30, func() {
		log.Fatalln("[ERROR]", "closing timeout, forcefully stopped")
	})

	cl := <-closer
	for _, v := range cl {
		v()
	}
	closer <- nil
}
