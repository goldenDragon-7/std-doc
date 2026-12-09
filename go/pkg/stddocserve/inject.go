package stddocserve

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"
)

var (
	mermaidUseRE     = regexp.MustCompile(`(?i)class\s*=\s*["'][^"']*\bmermaid\b`)
	canvasBoardMount = regexp.MustCompile(`(?is)<div data-canvas-board='([A-Za-z0-9_-]+)' class='canvas-embed' data-canvas-src='[^']*'>.*?class='canvas-frame' src='[^']*'`)
	canvasFrameSrc   = regexp.MustCompile(`class='canvas-frame' src='[^']*'`)
	canvasDataSrc    = regexp.MustCompile(`data-canvas-src='[^']*'`)
)

// injectHTML transforms an HTML page in memory so it talks to the mounted doc's
// path-scoped feedback, history, watcher, SSE events, codraw boards, and shared
// /lib assets — WITHOUT mutating the underlying file on disk (#15 leg 2).
func injectHTML(raw []byte, basePrefix, slug string) []byte {
	text := string(raw)
	libBase := basePrefix + "/lib"
	docBase := basePrefix + "/d/" + slug

	// If the page was previously wired against root "/lib/...", rewrite those
	// library references to basePrefix + "/lib/..." when served under a prefix.
	if basePrefix != "" {
		for _, asset := range []string{"feedback.css", "feedback.js", "style-lock.css", "style-lock.js", "mermaid.css", "mermaid.js", "vendor/svg-pan-zoom.min.js"} {
			text = strings.ReplaceAll(text, `href="/lib/`+asset+`"`, `href="`+libBase+`/`+asset+`"`)
			text = strings.ReplaceAll(text, `src="/lib/`+asset+`"`, `src="`+libBase+`/`+asset+`"`)
		}
	}

	cssTag := fmt.Sprintf(`<link rel="stylesheet" href="%s/feedback.css">`, libBase)
	jsTag := fmt.Sprintf(`<script src="%s/feedback.js" defer></script>`, libBase)
	styleLockCSSTag := fmt.Sprintf(`<link rel="stylesheet" href="%s/style-lock.css">`, libBase)
	styleLockJSTag := fmt.Sprintf(`<script src="%s/style-lock.js"></script>`, libBase)
	mermaidJSTag := fmt.Sprintf(`<script src="%s/mermaid.js" defer></script>`, libBase)

	// Host endpoint config + progressive SSE live-reload & zero-chrome presence
	// hook, injected synchronously before feedback.js (which is defer) runs.
	//
	// Browser connection-pool safety (HTTP/1.1 6-connection-per-origin limit):
	//   1. Defer opening EventSource until AFTER window.load finishes (+50ms) so
	//      initial HTML/CSS/JS/search-index never race SSE and the browser tab
	//      spinner always stops cleanly.
	//   2. Share AT MOST ONE host-wide EventSource (/api/v1/events) across all
	//      open tabs on this origin via navigator.locks + BroadcastChannel, so
	//      opening 10+ tabs never exhausts Chrome/Safari's 6-socket HTTP/1.1 pool.
	//   3. Close cleanly on pagehide/beforeunload (and visibility hidden in the
	//      non-locks fallback).
	// Single-user local docs never receive peers, so zero multiplayer chrome is
	// rendered unless active verified peers > 0 (INV-MP-4).
	if !strings.Contains(text, `id="stddoc-host-config"`) {
		fbURL, _ := json.Marshal(docBase + "/feedback")
		histURL, _ := json.Marshal(docBase + "/feedback/history.json")
		watchURL, _ := json.Marshal(docBase + "/feedback/watcher.json")
		inboxURL, _ := json.Marshal(basePrefix + "/api/v1/inbox/" + slug)
		eventsURL, _ := json.Marshal(docBase + "/events")
		eventsAllURL, _ := json.Marshal(basePrefix + "/api/v1/events")
		slugJSON, _ := json.Marshal(slug)
		hostCfgScript := fmt.Sprintf(
			`<script id="stddoc-host-config">window.__cfFeedbackUrl=%s;window.__cfHistoryUrl=%s;window.__cfWatcherUrl=%s;window.__cfInboxUrl=%s;window.__cfEventsUrl=%s;window.__cfEventsAllUrl=%s;window.__cfSlug=%s;(function(){if(typeof EventSource==="undefined")return;var mySlug=window.__cfSlug||"";var allUrl=window.__cfEventsAllUrl||"";function handle(type,data){if(type==="reload"){location.reload();return;}if(type==="presence"){try{var d=(typeof data==="string")?JSON.parse(data||"{}"):(data||{});var peers=Array.isArray(d.peers)?d.peers:[];var bar=document.getElementById("stddoc-mp-presence");if(!peers.length){if(bar&&bar.parentNode)bar.parentNode.removeChild(bar);return;}if(!bar){bar=document.createElement("div");bar.id="stddoc-mp-presence";bar.setAttribute("data-stddoc-presence","true");bar.style.cssText="position:fixed;bottom:12px;right:12px;z-index:9999;display:flex;gap:6px;align-items:center;padding:6px 10px;border-radius:999px;background:rgba(22,27,34,0.92);color:#e6edf3;border:1px solid #30363d;font:12px/1.2 ui-sans-serif,system-ui,sans-serif;box-shadow:0 4px 12px rgba(0,0,0,0.25);";document.body.appendChild(bar);}bar.textContent="";for(var i=0;i<peers.length;i++){var p=peers[i]||{};var chip=document.createElement("span");chip.style.cssText="padding:2px 7px;border-radius:999px;background:rgba(63,185,80,0.18);color:#3fb950;border:1px solid rgba(63,185,80,0.45);";chip.textContent=String(p.name||"peer")+(p.status?" ("+String(p.status)+")":"");bar.appendChild(chip);}}catch(_){}}}function start(){try{if(allUrl&&typeof BroadcastChannel!=="undefined"&&navigator.locks&&navigator.locks.request){var bc=new BroadcastChannel("stddoc-sse:"+allUrl);bc.onmessage=function(ev){var m=ev&&ev.data;if(m&&m.slug===mySlug)handle(m.type,m.data);};var release=null,es=null;var cleanup=function(){if(es){try{es.close();}catch(_){}es=null;}if(release){var r=release;release=null;r();}try{bc.close();}catch(_){}};window.addEventListener("pagehide",cleanup);window.addEventListener("beforeunload",cleanup);navigator.locks.request("stddoc-sse-leader:"+allUrl,function(){return new Promise(function(resolve){release=resolve;try{es=new EventSource(allUrl);["reload","presence"].forEach(function(t){es.addEventListener(t,function(ev){try{var env=JSON.parse(ev.data||"{}");if(env&&env.slug){if(env.slug===mySlug)handle(t,env.data);try{bc.postMessage({type:t,slug:env.slug,data:env.data});}catch(_){}}}catch(_){}});});}catch(_){resolve();}});}).catch(function(){});return;}var localEs=null;var syncVis=function(){if(document.visibilityState==="hidden"){if(localEs){try{localEs.close();}catch(_){}localEs=null;}return;}if(localEs)return;try{localEs=new EventSource(window.__cfEventsUrl);localEs.addEventListener("reload",function(){handle("reload",{});});localEs.addEventListener("presence",function(ev){handle("presence",ev.data);});}catch(_){}};document.addEventListener("visibilitychange",syncVis);window.addEventListener("pagehide",function(){if(localEs){try{localEs.close();}catch(_){}localEs=null;}});syncVis();}catch(_){}}if(document.readyState==="complete"){setTimeout(start,50);}else{window.addEventListener("load",function(){setTimeout(start,50);},{once:true});}})();</script>`,
			fbURL, histURL, watchURL, inboxURL, eventsURL, eventsAllURL, slugJSON,
		)
		text = insertBeforeTag(text, "</head>", "  "+hostCfgScript+"\n")
	}

	if !strings.Contains(text, cssTag) && !strings.Contains(text, `/lib/feedback.css"`) {
		text = insertBeforeTag(text, "</head>", "  "+cssTag+"\n")
	}
	if !strings.Contains(text, styleLockCSSTag) && !strings.Contains(text, `/lib/style-lock.css"`) {
		text = insertBeforeTag(text, "</head>", "  "+styleLockJSTag+"\n  "+styleLockCSSTag+"\n")
	}
	if !strings.Contains(text, jsTag) && !strings.Contains(text, `/lib/feedback.js"`) {
		text = insertBeforeTag(text, "</body>", "  "+jsTag+"\n")
	}

	if mermaidUseRE.MatchString(text) {
		if !strings.Contains(text, `/lib/mermaid.css"`) {
			mermaidHead := fmt.Sprintf(
				`<script src="https://cdn.jsdelivr.net/npm/mermaid@11/dist/mermaid.min.js"></script>`+"\n"+
					`  <script src="%s/vendor/svg-pan-zoom.min.js"></script>`+"\n"+
					`  <link rel="stylesheet" href="%s/mermaid.css">`,
				libBase, libBase,
			)
			text = insertBeforeTag(text, "</head>", "  "+mermaidHead+"\n")
		}
		if !strings.Contains(text, `/lib/mermaid.js"`) {
			text = insertBeforeTag(text, "</body>", "  "+mermaidJSTag+"\n")
		}
	}

	out := []byte(text)
	// Rewrite canvas mounts in memory to point to this mount's isolated board path.
	if bytes.Contains(out, []byte("data-canvas-board=")) {
		out = rewriteCanvasBoards(out, docBase+"/")
	}
	return out
}

func insertBeforeTag(doc, closingTag, snippet string) string {
	idx := strings.Index(strings.ToLower(doc), strings.ToLower(closingTag))
	if idx < 0 {
		return doc + "\n" + snippet
	}
	return doc[:idx] + snippet + doc[idx:]
}

func rewriteCanvasBoards(body []byte, baseURL string) []byte {
	return canvasBoardMount.ReplaceAllFunc(body, func(mount []byte) []byte {
		m := canvasBoardMount.FindSubmatch(mount)
		if m == nil {
			return mount
		}
		id := string(m[1])
		boardURL := baseURL + "board/" + id + "/"
		out := canvasDataSrc.ReplaceAll(mount, []byte("data-canvas-src='"+boardURL+"'"))
		out = canvasFrameSrc.ReplaceAll(out, []byte("class='canvas-frame' src='"+boardURL+"'"))
		return out
	})
}

func withCharset(ct string) string {
	if ct == "" {
		return ct
	}
	needs := strings.HasPrefix(ct, "text/") ||
		ct == "application/javascript" ||
		ct == "application/json" ||
		ct == "application/xml"
	if needs && !strings.Contains(strings.ToLower(ct), "charset=") {
		return ct + "; charset=utf-8"
	}
	return ct
}

// renderHubHTML renders the live multi-document Hub Dashboard served at GET /.
func renderHubHTML(mounts []Mount, basePrefix string) []byte {
	var b strings.Builder
	b.WriteString(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>std-doc Hub</title>
  <style>
    :root {
      --bg: #0d1117;
      --surface: #161b22;
      --border: #30363d;
      --text: #e6edf3;
      --muted: #8b949e;
      --accent: #58a6ff;
      --ok: #3fb950;
      --warn: #d29922;
    }
    * { box-sizing: border-box; }
    body {
      margin: 0;
      padding: 2rem;
      background: var(--bg);
      color: var(--text);
      font-family: ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif;
      line-height: 1.5;
    }
    .wrap { max-width: 1040px; margin: 0 auto; }
    header {
      display: flex;
      justify-content: space-between;
      align-items: baseline;
      border-bottom: 1px solid var(--border);
      padding-bottom: 1rem;
      margin-bottom: 1.5rem;
    }
    h1 { margin: 0; font-size: 1.5rem; letter-spacing: -0.02em; }
    .meta { color: var(--muted); font-size: 0.9rem; }
    .grid {
      display: grid;
      grid-template-columns: repeat(auto-fill, minmax(300px, 1fr));
      gap: 1rem;
    }
    .card {
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: 10px;
      padding: 1.1rem 1.25rem;
      display: flex;
      flex-direction: column;
      gap: 0.55rem;
      transition: border-color 0.15s ease;
    }
    .card:hover { border-color: var(--accent); }
    .card-head { display: flex; justify-content: space-between; align-items: center; gap: 0.5rem; }
    .slug {
      font-size: 1.05rem;
      font-weight: 600;
      color: var(--accent);
      text-decoration: none;
    }
    .slug:hover { text-decoration: underline; }
    .badge {
      font-size: 0.75rem;
      padding: 0.15rem 0.55rem;
      border-radius: 999px;
      border: 1px solid var(--border);
      color: var(--muted);
      white-space: nowrap;
    }
    .badge.unread {
      border-color: var(--warn);
      color: var(--warn);
      font-weight: 600;
    }
    .badge.clean { border-color: var(--ok); color: var(--ok); }
    .note { color: var(--text); font-size: 0.92rem; }
    .dir {
      font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
      font-size: 0.78rem;
      color: var(--muted);
      word-break: break-all;
    }
    .foot {
      display: flex;
      justify-content: space-between;
      font-size: 0.78rem;
      color: var(--muted);
      margin-top: auto;
      padding-top: 0.4rem;
      border-top: 1px solid var(--border);
    }
    .empty {
      background: var(--surface);
      border: 1px dashed var(--border);
      border-radius: 10px;
      padding: 2rem;
      text-align: center;
      color: var(--muted);
    }
    code {
      background: rgba(110, 118, 129, 0.2);
      padding: 0.1rem 0.35rem;
      border-radius: 4px;
    }
  </style>
</head>
<body>
  <div class="wrap">
    <header>
      <h1>std-doc Living Hub</h1>
      <div class="meta">`)
	fmt.Fprintf(&b, "%d mounted document(s)", len(mounts))
	b.WriteString(`</div>
    </header>
`)
	if len(mounts) == 0 {
		b.WriteString(`    <div class="empty">
      <p>No documents mounted yet.</p>
      <p>Mount one with <code>stddoc serve &lt;dir&gt;</code> or <code>POST `)
		b.WriteString(html.EscapeString(basePrefix + "/api/v1/mounts"))
		b.WriteString(`</code>.</p>
    </div>
`)
	} else {
		b.WriteString(`    <div class="grid">
`)
		for _, m := range mounts {
			url := m.URL
			if url == "" {
				url = basePrefix + "/d/" + m.Slug + "/"
			}
			badgeClass := "badge clean"
			badgeText := "0 open"
			if m.UnreadCount > 0 {
				badgeClass = "badge unread"
				badgeText = fmt.Sprintf("%d unread", m.UnreadCount)
			}
			updated := m.UpdatedAt.UTC().Format(time.RFC3339)
			b.WriteString(`      <article class="card">
        <div class="card-head">
          <a class="slug" href="`)
			b.WriteString(html.EscapeString(url))
			b.WriteString(`">`)
			b.WriteString(html.EscapeString(m.Slug))
			b.WriteString(`</a>
          <span class="`)
			b.WriteString(badgeClass)
			b.WriteString(`">`)
			b.WriteString(html.EscapeString(badgeText))
			b.WriteString(`</span>
        </div>
`)
			if m.Note != "" {
				b.WriteString(`        <div class="note">`)
				b.WriteString(html.EscapeString(m.Note))
				b.WriteString(`</div>
`)
			}
			b.WriteString(`        <div class="dir">`)
			b.WriteString(html.EscapeString(m.Dir))
			b.WriteString(`</div>
        <div class="foot">
          <span>`)
			fmt.Fprintf(&b, "%d page(s)", m.Pages)
			b.WriteString(`</span>
          <span>updated `)
			b.WriteString(html.EscapeString(updated))
			b.WriteString(`</span>
        </div>
      </article>
`)
		}
		b.WriteString(`    </div>
`)
	}
	b.WriteString(`  </div>
</body>
</html>
`)
	return []byte(b.String())
}
