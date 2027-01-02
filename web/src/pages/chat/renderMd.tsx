import ReactMarkdown from "react-markdown"
import remarkGfm from "remark-gfm"
import { Prism as SyntaxHighlighter } from "react-syntax-highlighter"
import { prism, vscDarkPlus } from "react-syntax-highlighter/dist/esm/styles/prism"
import { cn } from "@/lib/utils"
import { isSafeHttpUrl } from "@/lib/api"
import { useTheme } from "@/components/theme-provider"

const MD_PREFIX = "{{md:"
const MD_SUFFIX = "}}"

export const isMarkdownContent = (content: string): boolean => {
    if (!content) return false
    const t = content.trim()
    return t.startsWith(MD_PREFIX) && t.endsWith(MD_SUFFIX)
}

export const encodeMarkdown = (text: string): string => {
    return `${MD_PREFIX}${btoa(unescape(encodeURIComponent(text)))}${MD_SUFFIX}`
}

export const RenderMarkdown = ({ content, untrusted = false }: { content: string; untrusted?: boolean }) => {
    const { theme } = useTheme()
    const isDark = theme === 'dark' || (theme === 'system' && window.matchMedia('(prefers-color-scheme: dark)').matches)

    return (
        <div className="w-full min-w-0 overflow-x-auto scrollbar-none prose prose-sm dark:prose-invert max-w-none break-words">
            <ReactMarkdown
                remarkPlugins={[remarkGfm]}
                urlTransform={untrusted ? (url) => (isSafeHttpUrl(url) ? url : "") : undefined}
                components={{
                    p: ({ children }) => <p className="mb-2 last:mb-0 leading-relaxed break-words whitespace-pre-wrap">{children}</p>,
                    ul: ({ children }) => <ul className="list-disc pl-4 mb-2 space-y-1">{children}</ul>,
                    ol: ({ children }) => <ol className="list-decimal pl-4 mb-2 space-y-1">{children}</ol>,
                    li: ({ children }) => <li className="text-sm break-words">{children}</li>,
                    img: untrusted
                        ? ({ alt }) => <span className="text-xs italic text-muted-foreground">{alt ? `[Image: ${alt}]` : "[Image omitted]"}</span>
                        : undefined,
                    a: ({ href, children }) =>
                        untrusted && !isSafeHttpUrl(href)
                            ? <span>{children}</span>
                            : <a href={href} target="_blank" rel="noopener noreferrer" className="text-blue-500 hover:underline underline-offset-2 break-all">{children}</a>,
                    table: ({ children }) => (
                        <div className="not-prose my-2 w-full overflow-x-auto rounded-[var(--shape-radius-card,10px)] border border-border/60">
                            <table className="w-full border-collapse text-xs">{children}</table>
                        </div>
                    ),
                    thead: ({ children }) => <thead className="bg-muted/55">{children}</thead>,
                    th: ({ children }) => <th className="border border-border/40 px-2.5 py-1.5 text-left font-bold">{children}</th>,
                    td: ({ children }) => <td className="border border-border/40 px-2.5 py-1.5">{children}</td>,
                    code({ node, inline, className, children, ...props }: any) {
                        const match = /language-(\w+)/.exec(className || '')
                        const codeStr = String(children).replace(/\n$/, '')
                        return !inline && match ? (
                            <div className='not-prose rounded-lg mt-0 mb-3 border border-border/40 bg-muted/20 dark:bg-muted/10 group/code w-full min-w-0 flex flex-col overflow-hidden pt-2 pb-3 px-3'>
                                <div className='flex items-center px-3 py-1 bg-muted/50 border-b border-border/40 shrink-0 -mx-3 -mt-2 mb-1.5'>
                                    <span className='text-[10px] font-bold uppercase text-muted-foreground'>{match[1]}</span>
                                </div>
                                <div className="w-full overflow-x-auto scrollbar-thin scrollbar-thumb-primary/20">
                                    <SyntaxHighlighter
                                        style={isDark ? vscDarkPlus : prism}
                                        language={match[1]}
                                        PreTag="div"
                                        codeTagProps={{ style: { background: 'transparent', padding: 0 } }}
                                        customStyle={{
                                            margin: 0,
                                            padding: 0,
                                            fontSize: '11px',
                                            background: 'transparent',
                                            width: 'max-content',
                                            minWidth: '100%'
                                        }}
                                        {...props}
                                    >
                                        {codeStr}
                                    </SyntaxHighlighter>
                                </div>
                            </div>
                        ) : (
                            <code className={cn("bg-primary/10 text-inherit px-1.5 py-0.5 rounded font-mono text-[0.85em] border border-primary/20 break-all whitespace-pre-wrap", className)} {...props}>
                                {children}
                            </code>
                        )
                    }
                }}
            >
                {content}
            </ReactMarkdown>
        </div>
    )
}

const FORMAT_KEY = "wa-bot-format-messages"

/** Whether WhatsApp-style formatting (*bold*, _italic_, ~strike~, `mono`) is rendered. On unless turned off. */
export const isMessageFormattingEnabled = (): boolean => {
    try {
        return localStorage.getItem(FORMAT_KEY) !== "false"
    } catch {
        return true
    }
}

export const setMessageFormattingEnabled = (enabled: boolean) => {
    try {
        localStorage.setItem(FORMAT_KEY, String(enabled))
    } catch { /* storage unavailable: keep the default */ }
}

const BARE_LINK_TLDS = new Set([
    "ac", "ai", "app", "au", "be", "biz", "blog", "br", "ca", "cc", "cloud",
    "club", "co", "com", "de", "design", "dev", "edu", "eu", "fm", "fr", "fun",
    "gg", "gl", "gov", "id", "im", "in", "info", "ink", "io", "is", "it", "jp",
    "kr", "link", "live", "lol", "ly", "me", "my", "net", "news", "nl", "online",
    "org", "page", "ph", "pro", "sg", "shop", "site", "so", "social", "space",
    "store", "studio", "team", "tech", "th", "to", "tv", "uk", "us", "vc", "vn",
    "work", "world", "wtf", "xyz",
])

const isBareDomainUrl = (token: string): boolean => {
    if (!token || token.includes("@")) return false
    const hostEnd = token.search(/[/?#]/)
    const authority = hostEnd === -1 ? token : token.slice(0, hostEnd)
    const portIdx = authority.lastIndexOf(":")
    let host = authority
    if (portIdx !== -1) {
        const portStr = authority.slice(portIdx + 1)
        const port = Number(portStr)
        if (!/^\d+$/.test(portStr) || port <= 0 || port > 65535) return false
        host = authority.slice(0, portIdx)
    }
    if (host.length < 4 || !host.includes(".")) return false
    const labels = host.split(".")
    if (labels.some((l) => !l || l.startsWith("-") || l.endsWith("-") || !/^[A-Za-z0-9-]+$/.test(l))) {
        return false
    }
    return BARE_LINK_TLDS.has(labels[labels.length - 1].toLowerCase())
}

const trimTrailingLinkPunct = (text: string): { url: string; trailing: string } => {
    let end = text.length
    while (end > 0) {
        const ch = text[end - 1]
        const slice = text.slice(0, end)
        const unbalancedClose =
            (ch === ")" && (slice.match(/\(/g)?.length ?? 0) < (slice.match(/\)/g)?.length ?? 0)) ||
            (ch === "]" && (slice.match(/\[/g)?.length ?? 0) < (slice.match(/\]/g)?.length ?? 0))
        if (/[.,;:!?'"}>]/.test(ch) || unbalancedClose) {
            end -= 1
        } else {
            break
        }
    }
    return { url: text.slice(0, end), trailing: text.slice(end) }
}

const linkifyPlainText = (text: string, keyPrefix: string): React.ReactNode[] => {
    const out: React.ReactNode[] = []
    const tokenRe = /\S+/g
    let lastIndex = 0
    let match: RegExpExecArray | null
    while ((match = tokenRe.exec(text)) !== null) {
        const start = match.index
        const raw = match[0]
        if (start > lastIndex) {
            out.push(text.slice(lastIndex, start))
        }
        const leadMatch = raw.match(/^[([{"'<]*/)
        const lead = leadMatch ? leadMatch[0] : ""
        const inner = raw.slice(lead.length)
        const { url, trailing } = trimTrailingLinkPunct(inner)
        const lower = url.toLowerCase()
        let href: string | null = null
        if (lower.startsWith("https://") || lower.startsWith("http://")) {
            const body = url.slice(lower.indexOf("://") + 3)
            if (body.length > 4 && body.includes(".")) href = url
        } else if (lower.startsWith("www.") && url.length > 8 && url.includes(".")) {
            href = `https://${url}`
        } else if (
            !lead.endsWith("@") &&
            !lead.endsWith("/") &&
            !/[a-z0-9](?:www\.|https?:\/\/)/i.test(url) &&
            isBareDomainUrl(url)
        ) {
            href = `https://${url}`
        }
        if (href) {
            if (lead) out.push(lead)
            out.push(
                <a
                    key={`${keyPrefix}-${start}`}
                    href={href}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="text-blue-500 hover:underline underline-offset-2 break-all"
                >
                    {url}
                </a>,
            )
            if (trailing) out.push(trailing)
        } else {
            out.push(raw)
        }
        lastIndex = start + raw.length
    }
    if (lastIndex < text.length) {
        out.push(text.slice(lastIndex))
    }
    return out
}

// A marker opens at a word boundary before a non-space and closes after a
// non-space before a word boundary, on one line (WhatsApp's rule), so
// snake_case_words and "2 * 3 * 4" stay as typed.
const WORD = "\\p{L}\\p{N}"
const span = (marker: string) =>
    `(?<![${WORD}])${marker}(?=[^\\s${marker}])[^\\n]*?[^\\s]${marker}(?![${WORD}])`
const FORMAT_SPLIT = new RegExp(
    `(${span("\\*")}|${span("_")}|${span("~")}|${span("`")}|\\n|https?:\\/\\/[^\\s]+)`,
    "u",
)
const URL_SPLIT = /(\n|https?:\/\/[^\s]+)/g

const renderInline = (content: string, formatting: boolean): React.ReactNode[] => {
    const parts = formatting ? content.split(FORMAT_SPLIT) : content.split(URL_SPLIT)
    return parts.flatMap<React.ReactNode>((part, index) => {
        if (formatting && index % 2 === 1 && part.length > 2) {
            const inner = part.slice(1, -1)
            if (part.startsWith("*") && part.endsWith("*")) return [<strong key={index}>{renderInline(inner, true)}</strong>]
            if (part.startsWith("_") && part.endsWith("_")) return [<em key={index}>{renderInline(inner, true)}</em>]
            if (part.startsWith("~") && part.endsWith("~")) return [<del key={index}>{renderInline(inner, true)}</del>]
            if (part.startsWith("`") && part.endsWith("`")) {
                return [<code key={index} className="bg-primary/10 text-inherit px-1.5 py-0.5 rounded font-mono text-[0.85em] border border-primary/20">{inner}</code>]
            }
        }
        if (part === "\n") {
            return [<br key={index} />]
        }
        if (part.match(/^https?:\/\/[^\s]+$/)) {
            const { url, trailing } = trimTrailingLinkPunct(part)
            return [
                <a key={index} href={url} target="_blank" rel="noopener noreferrer" className="text-blue-500 hover:underline underline-offset-2 break-all">{url}</a>,
                ...(trailing ? [trailing] : []),
            ]
        }
        return linkifyPlainText(part, `p-${index}`)
    })
}

export const AICodeBlock = ({ language, code }: { language?: string; code: string }) => {
    const { theme } = useTheme()
    const isDark = theme === 'dark' || (theme === 'system' && window.matchMedia('(prefers-color-scheme: dark)').matches)
    const label = (language || "code").trim() || "code"
    const copyCode = () => {
        navigator.clipboard?.writeText(code).catch(() => {})
    }
    return (
        <div className="not-prose rounded-[var(--shape-radius-card,10px)] border border-border/60 bg-muted/35 w-full min-w-0 flex flex-col overflow-hidden">
            <div className="flex items-center justify-between px-3 py-1 bg-muted/65 border-b border-border/45 shrink-0">
                <span className="text-[10px] font-bold uppercase text-muted-foreground">{label}</span>
                <button
                    type="button"
                    onClick={(e) => { e.stopPropagation(); copyCode() }}
                    className="text-[10px] text-muted-foreground hover:text-primary cursor-pointer"
                >
                    Copy
                </button>
            </div>
            <div className="w-full overflow-x-auto scrollbar-thin scrollbar-thumb-primary/20 px-3 py-2">
                <SyntaxHighlighter
                    style={isDark ? vscDarkPlus : prism}
                    language={language || undefined}
                    PreTag="div"
                    codeTagProps={{ style: { background: 'transparent', padding: 0 } }}
                    customStyle={{
                        margin: 0,
                        padding: 0,
                        fontSize: '12px',
                        background: 'transparent',
                        width: 'max-content',
                        minWidth: '100%'
                    }}
                >
                    {code}
                </SyntaxHighlighter>
            </div>
        </div>
    )
}

export const renderFormattedContent = (content: string) => {
    if (!content) return null

    if (isMarkdownContent(content)) {
        try {
            const t = content.trim()
            const base64 = t.slice(MD_PREFIX.length, -MD_SUFFIX.length)
            const decoded = decodeURIComponent(escape(atob(base64)))
            return <RenderMarkdown content={decoded} />
        } catch { /* invalid base64, fall through to WA format */ }
    }

    return renderInline(content, isMessageFormattingEnabled())
}
