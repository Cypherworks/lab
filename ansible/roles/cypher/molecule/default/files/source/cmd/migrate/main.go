// A stand-in for the migrator. The role's own part is running it as the owner.
package main

import (
	"fmt"

	"cypher/standin"
)

func main() {
	standin.Read()
	fmt.Println("nothing to do")
}
