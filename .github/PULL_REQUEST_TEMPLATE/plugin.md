## Plugin

- Name and kind (payment gateway or control panel):
- Repository and version:
- What this pull request does: adds the plugin / updates it from version … to …
- Licence:
- Contact for bugs and security reports:

## How it was tested

<!-- On the real sandbox or a real panel: what you did, on which date, and what happened. -->

## Checklist

The requirements are explained in [`docs/PLUGINS.md`](https://github.com/tsdlamongan/whcms/blob/main/docs/PLUGINS.md#getting-a-plugin-into-the-official-image).

- [ ] Only `plugins.go`, `go.mod` and `go.sum` change
- [ ] `plugintest.Gateway` or `plugintest.Server` runs in the plugin's own tests and passes
- [ ] The signature and every payment status have a test (payment gateways)
- [ ] The plugin only talks to its own service, and reads no environment variables, files or database
- [ ] New dependencies are listed here, each with the reason it is needed
- [ ] `make cover` and `make lint` pass

## For the maintainer

- [ ] I read all of the plugin's code at this version, or every change since the last reviewed version
- [ ] I read the code of the dependencies it adds
- [ ] I installed it from the admin area and used it once
