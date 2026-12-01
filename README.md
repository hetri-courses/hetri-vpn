# README

## About

Hetri VPN is a Windows WireGuard client for San Francisco and Amsterdam.

## Amsterdam

Disconnect the current tunnel and run the x64 installer over the existing installation. Place your provisioned client profile at `%ProgramData%\HetriVPN\paw-ams.conf` with administrator privileges. The installer preserves existing profiles. Select **Amsterdam** and press the power button. Check for a recent handshake and public IPv4 address `209.38.44.241`. Amsterdam uses the routes in the provisioned full-tunnel profile. Disconnect before switching back to San Francisco.

You can configure the project by editing `wails.json`. More information about the project settings can be found
here: https://wails.io/docs/reference/project-config

## Live Development

To run in live development mode, run `wails dev` in the project directory. This will run a Vite development
server that will provide very fast hot reload of your frontend changes. If you want to develop in a browser
and have access to your Go methods, there is also a dev server that runs on http://localhost:34115. Connect
to this in your browser, and you can call your Go code from devtools.

## Building

To build a redistributable, production mode package, use `wails build`.
