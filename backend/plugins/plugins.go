// Package plugins lists the plugins compiled into this build. To add one,
// import its package and add a line here; docs/PLUGINS.md has the steps.
package plugins

import (
	"github.com/tsdlamongan/whcms/backend/internal/integration/cpanel"
	"github.com/tsdlamongan/whcms/backend/internal/integration/directadmin"
	"github.com/tsdlamongan/whcms/backend/internal/integration/duitku"
	"github.com/tsdlamongan/whcms/backend/pkg/plugin"
	"github.com/tsdlamongan/whcms/backend/plugins/winpay"
)

// Gateways are the payment gateways, in the order clients see them.
func Gateways() []plugin.GatewayPlugin {
	return []plugin.GatewayPlugin{
		duitku.Plugin(),
		winpay.Plugin(),
	}
}

// Servers are the control panels, in the order admins see them.
func Servers() []plugin.ServerPlugin {
	return []plugin.ServerPlugin{
		cpanel.Plugin(),
		directadmin.Plugin(),
	}
}
