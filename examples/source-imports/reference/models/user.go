// Copyright 2026 The Gecko Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package models

type User struct {
	Name string
}

const Prefix = "/sub"

func NewUser(name string) User {
	return User{Name: name}
}
