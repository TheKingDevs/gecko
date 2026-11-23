package models

type User struct {
	Name string
}

const Prefix = "/sub"

func NewUser(name string) User {
	return User{Name: name}
}
