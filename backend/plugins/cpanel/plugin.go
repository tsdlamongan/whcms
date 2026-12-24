package cpanel

import "github.com/tsdlamongan/whcms/backend/pkg/plugin"

// Plugin describes cPanel/WHM to the core.
func Plugin() plugin.ServerPlugin {
	return plugin.ServerPlugin{
		ID:   providerName,
		Name: "cPanel/WHM",
		About: plugin.About{
			Description: "Creates and manages hosting accounts on a WHM server.",
			Author:      "WHCMS", URL: "https://api.docs.cpanel.net",
		},
		Port:      defaultHTTPSPort,
		ClientURL: func(hostname string) string { return "https://" + hostname + ":2083" },
		New: func(h plugin.Host) plugin.ServerModule {
			return New(Config{TLSInsecureSkipVerify: h.SkipTLSVerify}, nil, h.Log, h.Clock)
		},
	}
}
