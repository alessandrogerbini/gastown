//go:build !darwin

package anthropic

func readKeychain(_ string) (*Credential, error) {
	return nil, errAllNotDarwin
}
