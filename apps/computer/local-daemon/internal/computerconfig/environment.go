package computerconfig

import (
	"os"
	"strings"
)

// ProcessEnvironment returns the current environment.
func ProcessEnvironment() map[string]string {
	result := make(map[string]string)
	for _, entry := range os.Environ() {
		if index := strings.IndexByte(entry, '='); index > 0 {
			result[entry[:index]] = entry[index+1:]
		}
	}
	return result
}

// RuntimeEnvironment keeps the user's own variables for a Runtime: Linger
// control state and any value equal to the Gateway credential never reach it.
func RuntimeEnvironment(source map[string]string, gatewayToken string) map[string]string {
	result := make(map[string]string)
	for key, value := range source {
		upperKey := strings.ToUpper(key)
		if (gatewayToken != "" && value == gatewayToken) || strings.HasPrefix(upperKey, "LINGER_") || strings.HasPrefix(upperKey, "RUNNER_GATEWAY_") || strings.HasPrefix(upperKey, "MIRROR_") || strings.HasPrefix(upperKey, "TEAMHUB_") || upperKey == "SERVICE_TOKEN" {
			continue
		}
		result[key] = value
	}
	return result
}
