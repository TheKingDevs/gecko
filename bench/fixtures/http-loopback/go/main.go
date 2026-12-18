// Copyright 2026 The Gecko Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
)

func handler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(200)
	w.Write([]byte("gecko"))
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/", handler)
	listener, listenErr := net.Listen("tcp", "127.0.0.1:0")
	if listenErr != nil {
		panic(listenErr)
	}
	server := &http.Server{Addr: listener.Addr().String(), Handler: mux}
	go func() {
		server.Serve(listener)
	}()
	url := "http://" + listener.Addr().String() + "/"
	resp, getErr := http.Get(url)
	if getErr != nil {
		panic(getErr)
	}
	body, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		panic(readErr)
	}
	resp.Body.Close()
	server.Close()
	fmt.Println(resp.StatusCode, string(body))
}
