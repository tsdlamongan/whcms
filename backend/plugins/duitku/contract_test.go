package duitku

import (
	"testing"

	"github.com/tsdlamongan/whcms/backend/pkg/plugin"
	"github.com/tsdlamongan/whcms/backend/pkg/plugin/plugintest"
)

func TestContract(t *testing.T) {
	plugintest.Gateway(t, Plugin(), "BC", func(apiURL string) plugin.Values {
		return plugin.Values{"merchant_code": "D1234", "api_key": "duitku-contract-key", "mode": "sandbox", "base_url": apiURL}
	})
}
