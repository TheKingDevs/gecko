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
