package web

import "embed"

// Assets embeds the complete  Deep Pine Green + Gold bilingual desktop UI inside the binary.
//
//go:embed index.html styles.css i18n.js app.js
var Assets embed.FS
