// Package anthropic brokers Anthropic API access for gt subcommands and dog
// plugins. It resolves the active credential (Keychain OAuth → credentials.json
// OAuth → env API key) without ever exposing the raw token to callers, and
// performs minimum-cost probes used by rate-limit monitoring.
package anthropic
