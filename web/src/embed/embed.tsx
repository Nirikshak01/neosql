import React, { useEffect, useState } from "react";
import ReactDOM from "react-dom/client";
import { Renderer } from "@openuidev/react-lang";
import { ThemeProvider, createTheme } from "@openuidev/react-ui";
import openuiCss from "@openuidev/react-ui/styles/index.css?inline";
import { emberBridge, library } from "../library";

const darkTheme = createTheme({
  background: "#0B0B0F",
  foreground: "#13131A",
  textNeutralPrimary: "#F3F3F6",
  interactiveAccentDefault: "#FF5A1F",
  borderDefault: "#2A2A33",
});

const lightTheme = createTheme({
  background: "#FFF4E6",
  foreground: "#FFF9F0",
  textNeutralPrimary: "#18181B",
  interactiveAccentDefault: "#FF5A1F",
  borderDefault: "#E6D8C5",
});

const EMBED_STYLES = `
:host {
  --ember-bg: #0B0B0F;
  --ember-surface: #13131A;
  --ember-border: #2A2A33;
  --ember-text: #F3F3F6;
  --ember-muted: #8E8EA0;
  --ember-accent: #FF5A1F;
  font-family: "Space Grotesk", -apple-system, BlinkMacSystemFont, sans-serif;
}
:host([data-theme="light"]) {
  --ember-bg: #FFF4E6;
  --ember-surface: #FFF9F0;
  --ember-border: #E6D8C5;
  --ember-text: #18181B;
  --ember-muted: #6B6661;
}
.ember-fab {
  position: fixed;
  right: 20px;
  bottom: 20px;
  width: 52px;
  height: 52px;
  border-radius: 14px;
  background: #0B0B0F;
  border: 1px solid #2A2A33;
  box-shadow: 0 10px 28px rgba(0,0,0,0.35);
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 2147483000;
}
.ember-panel {
  position: fixed;
  right: 20px;
  bottom: 84px;
  width: min(440px, calc(100vw - 32px));
  height: min(640px, calc(100vh - 110px));
  background: var(--ember-bg);
  color: var(--ember-text);
  border: 1px solid var(--ember-border);
  border-radius: 14px;
  box-shadow: 0 24px 60px rgba(0,0,0,0.45);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  z-index: 2147483000;
}
.ember-panel-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 12px 16px;
  background: var(--ember-surface);
  border-bottom: 1px solid var(--ember-border);
  font-weight: 600;
  font-size: 14px;
}
.ember-panel-body {
  flex: 1;
  overflow-y: auto;
  padding: 14px;
}
.ember-panel-foot {
  padding: 10px 12px;
  border-top: 1px solid var(--ember-border);
  background: var(--ember-surface);
  display: flex;
  gap: 8px;
}
.ember-panel-input {
  flex: 1;
  background: var(--ember-bg);
  color: var(--ember-text);
  border: 1px solid var(--ember-border);
  border-radius: 8px;
  padding: 8px 10px;
  font-size: 13px;
  outline: none;
}
.ember-panel-btn {
  background: var(--ember-accent);
  color: #fff;
  border: none;
  border-radius: 8px;
  padding: 8px 14px;
  font-weight: 600;
  font-size: 13px;
  cursor: pointer;
}
.ember-chip-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 12px;
}
.ember-chip-btn {
  background: var(--ember-surface);
  color: var(--ember-text);
  border: 1px solid var(--ember-border);
  border-radius: 8px;
  padding: 6px 10px;
  font-size: 12px;
  cursor: pointer;
}
.ember-stat-row { display: grid; grid-template-columns: repeat(auto-fit, minmax(120px, 1fr)); gap: 8px; margin-bottom: 10px; }
.ember-stat-card { background: var(--ember-surface); border: 1px solid var(--ember-border); border-radius: 10px; padding: 10px; }
.ember-stat-label { font-size: 11px; color: var(--ember-muted); }
.ember-stat-value { font-size: 18px; font-weight: 600; }
.ember-query-details { margin-top: 10px; border: 1px solid var(--ember-border); border-radius: 8px; padding: 6px 10px; font-size: 11px; }
`;

type ViewListener = (payload: { prompt: string; code: string }) => void;
type ChangeListener = (payload: { changeId: string }) => void;

type Controller = {
  open: () => void;
  close: () => void;
  ask: (text: string) => void;
  setContext: (ctx: Record<string, unknown>) => void;
  onView: (cb: ViewListener) => () => void;
  onChange: (cb: ChangeListener) => () => void;
};

function createEmbedWidget() {
  const script = document.currentScript as HTMLScriptElement | null;
  const srcUrl = script?.src ? new URL(script.src) : new URL(window.location.href);
  const baseUrl = srcUrl.origin;
  const token = script?.getAttribute("data-token") || "";
  const themeAttr = script?.getAttribute("data-theme") || "auto";

  const resolvedTheme: "dark" | "light" =
    themeAttr === "auto"
      ? window.matchMedia?.("(prefers-color-scheme: light)").matches
        ? "light"
        : "dark"
      : themeAttr === "light"
      ? "light"
      : "dark";

  const host = document.createElement("div");
  host.id = "ember-embed-host";
  host.setAttribute("data-theme", resolvedTheme);
  document.body.appendChild(host);

  const shadow = host.attachShadow({ mode: "open" });
  const styleEl = document.createElement("style");
  styleEl.textContent = openuiCss + "\n" + EMBED_STYLES;
  shadow.appendChild(styleEl);

  const mountNode = document.createElement("div");
  shadow.appendChild(mountNode);

  let pageContext: Record<string, unknown> = {};
  const viewListeners = new Set<ViewListener>();
  const changeListeners = new Set<ChangeListener>();
  let externalOpen: ((v: boolean) => void) | null = null;
  let externalAsk: ((q: string) => void) | null = null;

  const Widget = () => {
    const [open, setOpen] = useState(false);
    const [input, setInput] = useState("");
    const [source, setSource] = useState("");
    const [chips, setChips] = useState<Array<{ label: string; prompt: string }>>([]);
    const [code, setCode] = useState<string | null>(null);
    const [streaming, setStreaming] = useState(false);

    const headers = (): Record<string, string> => {
      const res: Record<string, string> = { "Content-Type": "application/json" };
      if (token) res["X-Ember-Token"] = token;
      return res;
    };

    useEffect(() => {
      externalOpen = setOpen;
      fetch(`${baseUrl}/api/sources`, { headers: headers() })
        .then((r) => r.json())
        .then((d) => {
          const first = d.sources?.[0]?.name || "";
          setSource(first);
          if (first) {
            fetch(`${baseUrl}/api/sources/${encodeURIComponent(first)}/chips`, { headers: headers() })
              .then((r) => r.json())
              .then((cd) => setChips(cd.chips || []))
              .catch(() => {});
          }
        })
        .catch(() => {});
    }, []);

    const askQuestion = async (text: string) => {
      const q = text.trim();
      if (!q) return;
      setOpen(true);
      setInput("");
      setCode("");
      setStreaming(true);
      const res = await fetch(`${baseUrl}/api/ask`, {
        method: "POST",
        headers: headers(),
        body: JSON.stringify({ source, prompt: q, context: pageContext }),
      });
      if (!res.body) {
        setStreaming(false);
        return;
      }
      const reader = res.body.getReader();
      const dec = new TextDecoder();
      let buf = "";
      let full = "";
      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        buf += dec.decode(value, { stream: true });
        const lines = buf.split("\n");
        buf = lines.pop() || "";
        for (const line of lines) {
          if (!line.startsWith("data:")) continue;
          try {
            const ev = JSON.parse(line.slice(5).trim());
            if (ev.type === "token" && ev.content) {
              full += ev.content;
              setCode(full);
            } else if (ev.type === "done" && ev.content && !full) {
              full = ev.content;
              setCode(full);
            }
          } catch {}
        }
      }
      setStreaming(false);
      viewListeners.forEach((cb) => cb({ prompt: q, code: full }));
    };

    useEffect(() => {
      externalAsk = (q: string) => {
        void askQuestion(q);
      };
      emberBridge.onApplyChange = async (changeId: string) => {
        const r = await fetch(`${baseUrl}/api/changes/apply`, {
          method: "POST",
          headers: headers(),
          body: JSON.stringify({ change_id: changeId }),
        });
        if (!r.ok) throw new Error("Apply failed");
        changeListeners.forEach((cb) => cb({ changeId }));
      };
    });

    const toolProvider = {
      query: async (args: Record<string, unknown>) => {
        const r = await fetch(`${baseUrl}/api/tools/query`, {
          method: "POST",
          headers: headers(),
          body: JSON.stringify(args),
        });
        return r.json();
      },
      propose_change: async (args: Record<string, unknown>) => {
        const r = await fetch(`${baseUrl}/api/tools/propose_change`, {
          method: "POST",
          headers: headers(),
          body: JSON.stringify(args),
        });
        return r.json();
      },
    };

    return (
      <ThemeProvider mode={resolvedTheme} lightTheme={lightTheme} darkTheme={darkTheme}>
        {open && (
          <div className="ember-panel" role="dialog" aria-label="Ember Data Assistant">
            <div className="ember-panel-head">
              <span>ember · {source || "connected"}</span>
              <button
                type="button"
                onClick={() => setOpen(false)}
                style={{ background: "transparent", border: "none", color: "inherit", cursor: "pointer" }}
              >
                ✕
              </button>
            </div>
            <div className="ember-panel-body">
              {code === null ? (
                <div>
                  <div style={{ fontSize: 13, color: "var(--ember-muted)" }}>
                    Ask anything about {source || "your database"}:
                  </div>
                  <div className="ember-chip-row">
                    {chips.map((c) => (
                      <button
                        key={c.label}
                        type="button"
                        className="ember-chip-btn"
                        onClick={() => void askQuestion(c.prompt)}
                      >
                        {c.label}
                      </button>
                    ))}
                  </div>
                </div>
              ) : (
                <Renderer
                  response={code}
                  library={library}
                  isStreaming={streaming}
                  toolProvider={toolProvider}
                />
              )}
            </div>
            <form
              className="ember-panel-foot"
              onSubmit={(e) => {
                e.preventDefault();
                void askQuestion(input);
              }}
            >
              <input
                className="ember-panel-input"
                placeholder="Ask your data…"
                value={input}
                onChange={(e) => setInput(e.target.value)}
              />
              <button type="submit" className="ember-panel-btn" disabled={streaming}>
                Ask
              </button>
            </form>
          </div>
        )}
        <button
          type="button"
          className="ember-fab"
          aria-label="Open Ember"
          onClick={() => setOpen((o) => !o)}
        >
          <svg width="26" height="26" viewBox="0 0 64 64" xmlns="http://www.w3.org/2000/svg">
            <g fill="#2A2A33">
              <circle cx="18" cy="18" r="4" /><circle cx="32" cy="18" r="4" /><circle cx="46" cy="18" r="4" />
              <circle cx="18" cy="32" r="4" /><circle cx="32" cy="32" r="4" /><circle cx="46" cy="32" r="4" />
              <circle cx="18" cy="46" r="4" /><circle cx="32" cy="46" r="4" />
            </g>
            <circle cx="46" cy="46" r="9" fill="#FF5A1F" opacity="0.25" />
            <circle cx="46" cy="46" r="5" fill="#FF5A1F" />
          </svg>
        </button>
      </ThemeProvider>
    );
  };

  ReactDOM.createRoot(mountNode).render(<Widget />);

  const api: Controller = {
    open: () => externalOpen?.(true),
    close: () => externalOpen?.(false),
    ask: (text: string) => externalAsk?.(text),
    setContext: (ctx: Record<string, unknown>) => {
      pageContext = ctx;
    },
    onView: (cb: ViewListener) => {
      viewListeners.add(cb);
      return () => viewListeners.delete(cb);
    },
    onChange: (cb: ChangeListener) => {
      changeListeners.add(cb);
      return () => changeListeners.delete(cb);
    },
  };

  (window as unknown as { Ember: Controller }).Ember = api;
}

if (typeof window !== "undefined") {
  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", createEmbedWidget);
  } else {
    createEmbedWidget();
  }
}
