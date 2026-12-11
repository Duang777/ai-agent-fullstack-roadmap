"""把 notes/ 下的课件渲染成 GitHub Pages 上的在线文章（docs/notes/*.html）。

用法：
    pip install markdown pygments
    python scripts/build_articles.py
"""
from __future__ import annotations

import html
import posixpath
import re
from pathlib import Path

import markdown
from pygments.formatters import HtmlFormatter  # noqa: F401  (确保 pygments 可用)

ROOT = Path(__file__).resolve().parent.parent
OUT = ROOT / "docs" / "notes"
REPO = "https://github.com/Duang777/ai-agent-fullstack-roadmap"

# 课件顺序。新增一课，在这里加一行。
MODULES = {"00": "00 · 基础功底", "01": "01 · LLM 原理与使用", "02": "02 · 工具调用与协议", "03": "03 · Agent 架构", "04": "04 · 框架与 SDK", "05": "05 · 记忆与检索"}

LESSONS = [
    ("notes/00-foundations/01-go.md", "00-01-go", "0.1", "Go 基础与并发", "5–6 小时"),
    ("notes/00-foundations/02-typescript.md", "00-02-typescript", "0.2", "TypeScript", "4–5 小时"),
    ("notes/00-foundations/03-python.md", "00-03-python", "0.3", "Python（够用即可）", "3–4 小时"),
    ("notes/00-foundations/04-streaming.md", "00-04-streaming", "0.4", "HTTP / SSE / WebSocket", "4–5 小时"),
    ("notes/00-foundations/05-engineering.md", "00-05-engineering", "0.5", "Git、Docker、Linux", "4–5 小时"),
    ("notes/00-foundations/06-database-cache.md", "00-06-database-cache", "0.6", "数据库与缓存", "5–6 小时"),
    ("notes/01-llm/01-transformer-tokenizer-sampling.md", "01-01-transformer-tokenizer-sampling", "1.1", "Transformer、Tokenizer 与采样", "5–6 小时"),
    ("notes/01-llm/02-mainstream-apis.md", "01-02-mainstream-apis", "1.2", "主流模型 API", "5–6 小时"),
    ("notes/01-llm/03-structured-output.md", "01-03-structured-output", "1.3", "结构化输出", "5–6 小时"),
    ("notes/01-llm/04-reasoning-models.md", "01-04-reasoning-models", "1.4", "推理模型", "5–6 小时"),
    ("notes/01-llm/05-prompt-caching.md", "01-05-prompt-caching", "1.5", "Prompt Caching", "5–6 小时"),
    ("notes/01-llm/06-context-engineering.md", "01-06-context-engineering", "1.6", "上下文工程", "5–6 小时"),
    ("notes/02-tools/01-function-calling.md", "02-01-function-calling", "2.1", "Function Calling / Tool Use", "5–6 小时"),
    ("notes/02-tools/02-mcp.md", "02-02-mcp", "2.2", "MCP", "5–6 小时"),
    ("notes/02-tools/03-a2a.md", "02-03-a2a", "2.3", "A2A（Agent-to-Agent）协议", "4–5 小时"),
    ("notes/02-tools/04-computer-use.md", "02-04-computer-use", "2.4", "Computer Use / Browser Use 代理", "4–5 小时"),
    ("notes/02-tools/05-code-sandbox.md", "02-05-code-sandbox", "2.5", "Code Execution 沙箱（E2B、Docker、gVisor）", "4–5 小时"),
    ("notes/03-agents/01-react-plan-reflexion.md", "03-01-react-plan-reflexion", "3.1", "ReAct、Plan-and-Execute、Reflexion", "3–4 小时"),
    ("notes/03-agents/02-agent-loop.md", "03-02-agent-loop", "3.2", "Agent Loop 设计：停止条件、预算、重试", "3–4 小时"),
    ("notes/03-agents/03-multi-agent.md", "03-03-multi-agent", "3.3", "多智能体：Supervisor、Handoff、Swarm", "3–4 小时"),
    ("notes/03-agents/04-long-running.md", "03-04-long-running", "3.4", "长任务 Agent：检查点、可恢复执行、Human-in-the-loop", "3–4 小时"),
    ("notes/03-agents/05-agent-state.md", "03-05-agent-state", "3.5", "Agent 状态与数据模型：事件溯源与完整重放", "3–4 小时"),
    ("notes/03-agents/06-coding-agent.md", "03-06-coding-agent", "3.6", "Coding Agent 架构：拆解 Claude Code、Codex、SWE-agent", "3–4 小时"),
    ("notes/03-agents/07-deep-research.md", "03-07-deep-research", "3.7", "Deep Research Agent 架构：拆解 Anthropic Research、OpenAI、Gemini", "3–4 小时"),
    ("notes/04-frameworks/01-langgraph.md", "04-01-langgraph", "4.1", "LangGraph：状态图、持久化与 interrupt", "4–5 小时"),
    ("notes/04-frameworks/02-openai-agents-sdk.md", "04-02-openai-agents-sdk", "4.2", "OpenAI Agents SDK：Runner 循环、handoff、guardrail 与 RunState", "4–5 小时"),
    ("notes/04-frameworks/03-claude-agent-sdk.md", "04-03-claude-agent-sdk", "4.3", "Claude Agent SDK：agent 循环、六步权限、hooks、子 agent 与会话", "4–5 小时"),
    ("notes/04-frameworks/04-go-ecosystem.md", "04-04-go-ecosystem", "4.4", "Go 生态：Eino、Genkit Go 与官方 MCP Go SDK", "4–5 小时"),
    ("notes/04-frameworks/05-ts-ecosystem.md", "04-05-ts-ecosystem", "4.5", "TS 生态：Vercel AI SDK、Mastra 与 OpenAI Agents SDK (JS)", "4–5 小时"),
    ("notes/04-frameworks/06-no-framework.md", "04-06-no-framework", "4.6", "框架取舍：何时不用框架", "3–4 小时"),
    ("notes/05-memory/01-embedding-vector-db.md", "05-01-embedding-vector-db", "5.1", "Embedding 与向量库：pgvector、Qdrant、Milvus", "4–5 小时"),
    ("notes/05-memory/02-chunking-hybrid-rerank.md", "05-02-chunking-hybrid-rerank", "5.2", "分块、混合检索（BM25 + 向量）与 Rerank", "4–5 小时"),
    ("notes/05-memory/03-graphrag-agentic-rag.md", "05-03-graphrag-agentic-rag", "5.3", "GraphRAG 与 Agentic RAG", "4–5 小时"),
    ("notes/05-memory/04-agent-memory.md", "05-04-agent-memory", "5.4", "Agent 记忆：短期、长期、情景记忆与上下文压缩", "4–5 小时"),
]

CSS = r"""
:root{
  --bg:#0a0a0a;--surface:#111;--text:#ededed;--text-2:#a1a1a1;--text-3:rgb(255 255 255/.4);
  --line:rgb(255 255 255/.1);--line-2:rgb(255 255 255/.06);
  --body:#d4d4d4;--code-bg:#1a1a1a;--pre-bg:#0f0f0f;--nav-bg:rgb(10 10 10/.8);--sb:#2a2a2a;--sb-h:#3a3a3a;
  --sans:Inter,-apple-system,BlinkMacSystemFont,"SF Pro Text","PingFang SC","Hiragino Sans GB","Noto Sans SC","Microsoft YaHei","Helvetica Neue",sans-serif;
  --mono:ui-monospace,"SF Mono",SFMono-Regular,Menlo,Consolas,"Liberation Mono",monospace;
}
*{box-sizing:border-box}
html{color-scheme:dark}
:root[data-theme="light"]{--bg:#fff;--surface:#fafafa;--text:#0a0a0a;--text-2:#555;--text-3:rgb(0 0 0/.42);--line:rgb(0 0 0/.1);--line-2:rgb(0 0 0/.06);--body:#333;--code-bg:#f2f2f2;--pre-bg:#fafafa;--nav-bg:rgb(255 255 255/.85);--sb:#d4d4d4;--sb-h:#bdbdbd}
:root[data-theme="light"]{color-scheme:light}
.toc{scrollbar-width:none}.toc::-webkit-scrollbar{display:none}
html{scrollbar-width:thin;scrollbar-color:var(--sb) transparent}
::-webkit-scrollbar{width:8px;height:8px}::-webkit-scrollbar-track{background:transparent}::-webkit-scrollbar-thumb{background:var(--sb);border-radius:8px}::-webkit-scrollbar-thumb:hover{background:var(--sb-h)}
html{scroll-behavior:smooth;scroll-padding-top:80px}
body{margin:0;background:var(--bg);color:var(--text);font-family:var(--sans);font-size:16px;line-height:1.8;-webkit-font-smoothing:antialiased}
a{color:inherit}
.nav{position:sticky;top:0;z-index:10;height:56px;display:flex;align-items:center;justify-content:space-between;padding:0 24px;border-bottom:1px solid var(--line);background:var(--nav-bg);backdrop-filter:blur(12px)}
.nav__brand{display:flex;align-items:center;gap:10px;text-decoration:none;font-size:14px;font-weight:500}
.nav__dot{width:10px;height:10px;border-radius:3px;background:var(--text)}
.nav__links{display:flex;gap:20px;font-size:14px;color:var(--text-2)}
.nav__links a{text-decoration:none}.nav__links a:hover{color:var(--text)}
.wrap{max-width:1200px;margin:0 auto;padding:0 24px;display:grid;grid-template-columns:220px minmax(0,1fr);gap:56px}
.toc{position:sticky;top:80px;align-self:start;max-height:calc(100vh - 100px);overflow:auto;padding:40px 0 40px;font-size:13px;line-height:1.6}
.toc__label{font-family:var(--mono);font-size:11px;letter-spacing:.08em;color:var(--text-3);text-transform:uppercase;margin-bottom:12px}
.toc ul{list-style:none;margin:0;padding:0}
.toc li{margin:0}
.toc a{display:block;padding:4px 0 4px 12px;border-left:1px solid var(--line);color:var(--text-2);text-decoration:none}
.toc a:hover,.toc a.on{color:var(--text);border-left-color:var(--text)}
.toc ul ul a{padding-left:24px;font-size:12.5px;color:var(--text-3)}
.toc ul ul a:hover,.toc ul ul a.on{color:var(--text)}
article{min-width:0;max-width:760px;padding:48px 0 96px}
.meta{font-family:var(--mono);font-size:12px;letter-spacing:.06em;color:var(--text-3);margin-bottom:16px}
article h1.title{font-size:40px;line-height:1.2;letter-spacing:-.02em;font-weight:600;margin:0 0 24px}
article h1{font-size:28px;line-height:1.3;letter-spacing:-.01em;font-weight:600;margin:72px 0 20px;padding-top:32px;border-top:1px solid var(--line)}
article h2{font-size:22px;line-height:1.4;font-weight:600;margin:48px 0 16px}
article h3{font-size:18px;font-weight:600;margin:36px 0 12px}
article h4{font-size:16px;font-weight:600;margin:28px 0 8px}
article p{margin:0 0 18px;color:var(--body)}
article strong{color:var(--text);font-weight:600}
article ul,article ol{padding-left:22px;margin:0 0 18px;color:var(--body)}
article li{margin:4px 0}
article a{text-decoration:underline;text-decoration-color:var(--text-3);text-underline-offset:3px}
article a:hover{text-decoration-color:var(--text)}
article hr{border:0;border-top:1px solid var(--line);margin:48px 0}
article blockquote{margin:0 0 20px;padding:12px 18px;border-left:2px solid var(--text-2);background:var(--surface);border-radius:0 8px 8px 0;color:var(--text-2)}
article blockquote p{margin:6px 0;color:var(--text-2)}
article code{font-family:var(--mono);font-size:.88em;background:var(--code-bg);border:1px solid var(--line-2);border-radius:5px;padding:1px 6px}
article pre{position:relative;margin:0 0 22px;padding:16px 18px;background:var(--pre-bg);border:1px solid var(--line);border-radius:10px;overflow:auto;font-size:13.5px;line-height:1.65}
article pre code{background:none;border:0;padding:0;font-size:inherit}
.code{position:relative}
.code__lang{position:absolute;top:8px;right:46px;font-family:var(--mono);font-size:11px;color:var(--text-3);z-index:1}
.code__copy{position:absolute;top:6px;right:8px;z-index:1;font:11px var(--mono);color:var(--text-2);background:var(--code-bg);border:1px solid var(--line);border-radius:6px;padding:2px 7px;cursor:pointer}
.code__copy:hover{color:var(--text)}
.tbl{overflow-x:auto;margin:0 0 22px;border:1px solid var(--line);border-radius:10px}
article table{border-collapse:collapse;width:100%;font-size:14px}
article th,article td{padding:10px 14px;border-bottom:1px solid var(--line-2);text-align:left;vertical-align:top}
article th{font-weight:600;background:var(--surface);color:var(--text)}
article tr:last-child td{border-bottom:0}
article details{margin:0 0 18px;border:1px solid var(--line);border-radius:10px;padding:10px 16px;background:var(--surface)}
article summary{cursor:pointer;font-weight:500}
.pager{display:grid;grid-template-columns:1fr 1fr;gap:16px;margin-top:72px;padding-top:32px;border-top:1px solid var(--line)}
.pager a{display:block;padding:16px 18px;border:1px solid var(--line);border-radius:10px;text-decoration:none}
.pager a:hover{border-color:var(--text-2)}
.pager span{display:block;font-family:var(--mono);font-size:11px;letter-spacing:.06em;color:var(--text-3)}
.pager .next{text-align:right;grid-column:2}
.foot{margin-top:40px;font-size:13px;color:var(--text-3)}
/* 代码高亮：黑白灰为主 */
.hl .c,.hl .c1,.hl .cm,.hl .ch,.hl .cs,.hl .cp,.hl .cpf{color:#6b6b6b;font-style:italic}
.hl .k,.hl .kd,.hl .kn,.hl .kr,.hl .kt,.hl .kc,.hl .kp,.hl .ow{color:#ffffff;font-weight:600}
.hl .s,.hl .s1,.hl .s2,.hl .sb,.hl .sc,.hl .sd,.hl .se,.hl .sh,.hl .si,.hl .sx,.hl .sr,.hl .ss,.hl .dl,.hl .sa{color:#86efac}
.hl .m,.hl .mi,.hl .mf,.hl .mh,.hl .mo,.hl .il{color:#fcd34d}
.hl .nf,.hl .fm,.hl .nc,.hl .nn{color:#e5e5e5;font-weight:500}
.hl .nb,.hl .bp,.hl .nd,.hl .na,.hl .nt{color:#bdbdbd}
.hl .o,.hl .p{color:#9a9a9a}
.hl .gd{color:#fca5a5}.hl .gi{color:#86efac}
.hl{color:#d4d4d4}
:root[data-theme="light"] .hl{color:#262626}
:root[data-theme="light"] .hl .c,:root[data-theme="light"] .hl .c1,:root[data-theme="light"] .hl .cm,:root[data-theme="light"] .hl .ch,:root[data-theme="light"] .hl .cs,:root[data-theme="light"] .hl .cp,:root[data-theme="light"] .hl .cpf{color:#8a8a8a}
:root[data-theme="light"] .hl .k,:root[data-theme="light"] .hl .kd,:root[data-theme="light"] .hl .kn,:root[data-theme="light"] .hl .kr,:root[data-theme="light"] .hl .kt,:root[data-theme="light"] .hl .kc,:root[data-theme="light"] .hl .kp,:root[data-theme="light"] .hl .ow{color:#000}
:root[data-theme="light"] .hl .s,:root[data-theme="light"] .hl .s1,:root[data-theme="light"] .hl .s2,:root[data-theme="light"] .hl .sb,:root[data-theme="light"] .hl .sc,:root[data-theme="light"] .hl .sd,:root[data-theme="light"] .hl .se,:root[data-theme="light"] .hl .sh,:root[data-theme="light"] .hl .si,:root[data-theme="light"] .hl .sx,:root[data-theme="light"] .hl .sr,:root[data-theme="light"] .hl .ss,:root[data-theme="light"] .hl .dl,:root[data-theme="light"] .hl .sa{color:#15803d}
:root[data-theme="light"] .hl .m,:root[data-theme="light"] .hl .mi,:root[data-theme="light"] .hl .mf,:root[data-theme="light"] .hl .mh,:root[data-theme="light"] .hl .mo,:root[data-theme="light"] .hl .il{color:#b45309}
:root[data-theme="light"] .hl .nf,:root[data-theme="light"] .hl .fm,:root[data-theme="light"] .hl .nc,:root[data-theme="light"] .hl .nn{color:#171717}
:root[data-theme="light"] .hl .nb,:root[data-theme="light"] .hl .bp,:root[data-theme="light"] .hl .nd,:root[data-theme="light"] .hl .na,:root[data-theme="light"] .hl .nt{color:#525252}
:root[data-theme="light"] .hl .o,:root[data-theme="light"] .hl .p{color:#6b6b6b}
:root[data-theme="light"] .hl .gd{color:#b91c1c}:root[data-theme="light"] .hl .gi{color:#15803d}
.nav__right{display:flex;align-items:center;gap:20px}
.theme-toggle{display:inline-flex;align-items:center;justify-content:center;width:32px;height:32px;border-radius:8px;border:1px solid var(--line);background:transparent;color:var(--text);cursor:pointer}
.theme-toggle:hover{border-color:var(--text-2)}
.theme-toggle svg{width:15px;height:15px}
.theme-toggle .i-moon,:root[data-theme="light"] .theme-toggle .i-sun{display:none}
:root[data-theme="light"] .theme-toggle .i-moon{display:block}
@media (max-width:960px){.wrap{grid-template-columns:1fr;gap:0}.toc{display:none}article h1.title{font-size:30px}.nav__links a.hide-sm{display:none}}
"""

JS = r"""
document.getElementById("theme-toggle").addEventListener("click",function(){var r=document.documentElement,n=r.getAttribute("data-theme")==="light"?"dark":"light";r.setAttribute("data-theme",n);try{localStorage.setItem("x-theme",n)}catch(e){}});
document.querySelectorAll('article pre').forEach(function(pre){
  var b=document.createElement('button');b.className='code__copy';b.textContent='复制';
  b.onclick=function(){navigator.clipboard.writeText(pre.innerText).then(function(){b.textContent='已复制';setTimeout(function(){b.textContent='复制'},1200)})};
  pre.parentNode.insertBefore(b,pre);
});
var links=[].slice.call(document.querySelectorAll('.toc a')),map={};
links.forEach(function(a){map[decodeURIComponent(a.getAttribute('href').slice(1))]=a});
var io=new IntersectionObserver(function(es){es.forEach(function(e){if(e.isIntersecting&&map[e.target.id]){links.forEach(function(l){l.classList.remove('on')});map[e.target.id].classList.add('on')}})},{rootMargin:'-80px 0px -70% 0px'});
document.querySelectorAll('article h1[id],article h2[id]').forEach(function(h){io.observe(h)});
"""


def slugify(value: str, separator: str) -> str:
    value = re.sub(r"<[^>]+>", "", value)
    value = re.sub(r"[^\w\u4e00-\u9fff\- ]", "", value).strip().lower()
    return re.sub(r"[\s]+", separator, value) or "s"


def rewrite_links(body: str, src: str) -> str:
    """把课件里的相对链接改成 GitHub 地址，课件之间的链接改成在线文章地址。"""
    base = posixpath.dirname(src)
    md2slug = {p: s for p, s, *_ in LESSONS}

    def fix(m: re.Match) -> str:
        href = m.group(1)
        if re.match(r"^(https?:|mailto:|#)", href):
            return m.group(0)
        path, _, frag = href.partition("#")
        target = posixpath.normpath(posixpath.join(base, path))
        if target in md2slug:
            new = f"{md2slug[target]}.html" + (f"#{frag}" if frag else "")
        else:
            kind = "tree" if not posixpath.splitext(target)[1] else "blob"
            new = f"{REPO}/{kind}/main/{target}" + (f"#{frag}" if frag else "")
        return f'href="{new}"'

    return re.sub(r'href="([^"]+)"', fix, body)


def render(src: str) -> tuple[str, str, str]:
    text = (ROOT / src).read_text(encoding="utf-8")
    first, _, rest = text.partition("\n")
    title = first.lstrip("# ").strip()
    md = markdown.Markdown(
        extensions=["extra", "codehilite", "toc", "sane_lists"],
        extension_configs={
            "codehilite": {"css_class": "hl", "guess_lang": False},
            "toc": {"toc_depth": "1-2", "slugify": slugify},
        },
    )
    body = md.convert(rest)
    body = re.sub(r"<table>", '<div class="tbl"><table>', body)
    body = re.sub(r"</table>", "</table></div>", body)
    body = rewrite_links(body, src)
    return title, body, md.toc


def page(i: int) -> str:
    src, slug, num, short, _ = LESSONS[i]
    title, body, toc = render(src)
    toc = re.sub(r'<div class="toc">\s*', "", toc).rstrip()
    toc = re.sub(r"</div>$", "", toc)
    prev_html = next_html = ""
    if i > 0:
        p = LESSONS[i - 1]
        prev_html = f'<a class="prev" href="{p[1]}.html"><span>← 上一课 {p[2]}</span>{html.escape(p[3])}</a>'
    if i < len(LESSONS) - 1:
        n = LESSONS[i + 1]
        next_html = f'<a class="next" href="{n[1]}.html"><span>下一课 {n[2]} →</span>{html.escape(n[3])}</a>'
    desc = html.escape(title)
    return f"""<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>{desc} · AI Agent 全栈</title>
<meta name="description" content="{desc}。duang777 的 AI Agent 全栈公开学习课件。" />
<script>try{{document.documentElement.setAttribute("data-theme",localStorage.getItem("x-theme")==="light"?"light":"dark")}}catch(e){{document.documentElement.setAttribute("data-theme","dark")}}</script>
<style>{CSS}</style>
</head>
<body>
<header class="nav">
  <a class="nav__brand" href="../index.html"><span class="nav__dot"></span>AI Agent 全栈</a>
  <div class="nav__right">
  <nav class="nav__links">
    <a href="../index.html#progress">课件</a>
    <a class="hide-sm" href="{REPO}/blob/main/ROADMAP.md">路线图</a>
    <a href="{REPO}/blob/main/{src}">在 GitHub 上查看</a>
  </nav>
  <button class="theme-toggle" id="theme-toggle" type="button" aria-label="切换浅色 / 深色" title="切换浅色 / 深色"><svg class="i-sun" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41"/></svg><svg class="i-moon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/></svg></button>
  </div>
</header>
<div class="wrap">
  <aside class="toc"><div class="toc__label">本课目录</div>{toc}</aside>
  <article>
    <div class="meta">模块 {MODULES[slug[:2]]} · 第 {num} 课</div>
    <h1 class="title">{html.escape(title)}</h1>
    {body}
    <nav class="pager">{prev_html}{next_html}</nav>
    <p class="foot">© 2026 duang777 · 课件源文件：<a href="{REPO}/blob/main/{src}">{src}</a></p>
  </article>
</div>
<script>{JS}</script>
</body>
</html>
"""


def main() -> None:
    OUT.mkdir(parents=True, exist_ok=True)
    for i, (_, slug, *_rest) in enumerate(LESSONS):
        (OUT / f"{slug}.html").write_text(page(i), encoding="utf-8")
        print("wrote", OUT / f"{slug}.html")


if __name__ == "__main__":
    main()
