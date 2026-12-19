package main

import (
	"crypto/tls"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/fkgi/smpp"
)

func startServer() {

	addr := ":2775"
	if a := os.Getenv("LOCAL_ADDR"); a != "" {
		_, _, e := net.SplitHostPort(a)
		if e != nil {
			a = a + ":2775"
		}
		if tcpaddr, e := net.ResolveTCPAddr("tcp", a); e != nil {
			log.Fatalln("[ERROR]", "invalid local address:", e)
		} else {
			addr = tcpaddr.String()
		}
	}

	var l net.Listener
	if os.Getenv("TLS") == "yes" {
		cr := os.Getenv("CRT_FILE")
		ky := os.Getenv("KEY_FILE")
		log.Println("[INFO]", "listening SMPP on", addr, "with TLS",
			"\n| Cert file:", cr,
			"\n| Key file :", ky)

		if cer, e := tls.LoadX509KeyPair(cr, ky); e != nil {
			log.Fatalln("[ERROR]", "failed to load TLS cert:", e)
		} else if l, e = tls.Listen("tcp", addr, &tls.Config{
			InsecureSkipVerify: true,
			Certificates:       []tls.Certificate{cer}}); e != nil {
			log.Fatalln("[ERROR]", "failed to listen:", e)
		}
	} else {
		log.Println("[INFO]", "listening SMPP on", addr, "without TLS")
		var e error
		if l, e = net.Listen("tcp", addr); e != nil {
			log.Fatalln("[ERROR]", "failed to listen:", e)
		}
	}

	go func() {
		sigc := make(chan os.Signal, 1)
		signal.Notify(sigc, syscall.SIGINT, syscall.SIGTERM, os.Interrupt)
		<-sigc
		log.Println("[INFO]", "interrupted, closing connections")
		l.Close()
	}()

	binds = make([]*smpp.Bind, 10)
	c, e := l.Accept()
	for ; e == nil; c, e = l.Accept() {
		log.Printf("[INFO] transport connection up\n| peer : %s", c.RemoteAddr().String())
		go func(c net.Conn) {
			bind := smpp.Bind{}
			bind.BindType = smpp.NilBind
			for i, b := range binds {
				if b == nil {
					binds[i] = &bind
					log.Println("[INFO]", "bind: closed, error=", bind.ListenAndServe(c))
					binds[i] = nil
					break
				}
			}
			c.Close()
		}(c)
	}
	l.Close()
	log.Println("[WARN]", "transport listener closed:", e)

	for _, b := range binds {
		if b != nil {
			b.Close()
		}
	}
}
