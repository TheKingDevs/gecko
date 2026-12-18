// Copyright 2026 The Gecko Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"fmt"
	"strings"

	config "pgk"
	"pgk/model/user"
	"pgk/models"
)

func main() {
	model := models.NewUser("gecko")
	fmt.Println(strings.ToUpper(model.Name) + ":" + config.Greeting + models.Prefix + ":" + user.Label() + ":" + config.Greeting)
}
