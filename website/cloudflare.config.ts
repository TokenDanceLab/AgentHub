// Cloudflare Workers Static Assets project configuration.
//
// Deployment shape: assets-only. `cf deploy out` uploads the prebuilt Astro
// output as a Worker with static assets and no Worker script, so this file
// deliberately declares no `entrypoint`.
//
// The Worker name must be pinned here: without this file `cf` derives the name
// from package.json (`@tokendance-site/hub` -> `tokendance-site-hub`), which is
// not the production Worker name.
//
// Production is attached with a Worker route rather than a custom domain: the
// hostname keeps a proxied DNS record, so moving traffic off Pages needs no DNS
// gap. `workersDev` and `previewUrls` stay off so the site has exactly one
// public URL.
export default {
	worker: {
		name: "tokendance-hub-web",
		compatibilityDate: "2026-12-09",
		workersDev: false,
		previewUrls: false,
		assets: {
			// Pages served out/404.html automatically; Workers needs it explicit.
			// htmlHandling defaults to "auto-trailing-slash", matching Pages.
			notFoundHandling: "404-page",
		},
		triggers: [
			{ type: "fetch", pattern: "hub.tokendancelab.com/*", zone: "tokendancelab.com" },
		],
	},
};
