package directadmin

import "github.com/tsdlamongan/whcms/backend/pkg/plugin"

// Plugin describes DirectAdmin to the core.
func Plugin() plugin.ServerPlugin {
	return plugin.ServerPlugin{
		ID:        providerName,
		Name:      "DirectAdmin",
		Port:      2222,
		ClientURL: func(hostname string) string { return "https://" + hostname + ":2222" },
		New: func(h plugin.Host) plugin.ServerModule {
			return New(Config{TLSInsecureSkipVerify: h.SkipTLSVerify}, nil, h.Log, h.Clock)
		},
	}
}
