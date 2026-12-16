import React, { useState, useRef, useEffect } from 'react'
import { ArrowUp, X, Loader2, Sparkles, Check, ArrowUpRight, Copy, Code2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
	Sheet,
	SheetContent,
	SheetHeader,
	SheetTitle,
} from '@/components/ui/sheet'
import { Textarea } from '@/components/ui/textarea'
import {
	Select,
	SelectContent,
	SelectItem,
	SelectTrigger,
	SelectValue,
} from '@/components/ui/select'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { Prism as SyntaxHighlighter } from 'react-syntax-highlighter'
import { vscDarkPlus } from 'react-syntax-highlighter/dist/esm/styles/prism'
import { cn } from '@/lib/utils'
import { api } from '@/lib/api'

const AI_MODELS = [
	{ value: 'gemma-3-27b-it', label: 'Gemma 3 27B' },
	{ value: 'gemma-4-31b-it', label: 'Gemma 4 31B' },
	{ value: 'gemma-4-26b-a4b-it', label: 'Gemma 4 26B A4B' },
	{ value: 'gemini-3.1-flash-lite-preview', label: 'Gemini 3.1 Flash Lite' },
] as const

const QUICK_PROMPTS = [
	'Explain this script',
	'Add error handling',
	'Simplify and clean up',
]

interface Message {
	role: 'user' | 'assistant'
	content: string
	timestamp: string
}

function formatMessageTime(date = new Date()): string {
	return date.toLocaleTimeString([], {
		hour: '2-digit',
		minute: '2-digit',
		hour12: false,
	})
}

function extractLuaCode(content: string): string | null {
	const match = content.match(/```lua\n([\s\S]*?)```/)
	return match && match[1] ? match[1].trim() : null
}

export interface AIAssistantPanelProps {
	currentCode?: string
	onApplyCode?: (code: string) => void
	resetKey?: number
	contextLabel?: string
}

export function AIAssistantPanel({
	currentCode,
	onApplyCode,
	resetKey = 0,
	contextLabel = 'script',
}: AIAssistantPanelProps) {
	const [prompt, setPrompt] = useState('')
	const [messages, setMessages] = useState<Message[]>([])
	const [isLoading, setIsLoading] = useState(false)
	const [selectedModel, setSelectedModel] = useState('gemma-3-27b-it')
	const [appliedKey, setAppliedKey] = useState<string | null>(null)
	const [copiedIdx, setCopiedIdx] = useState<number | null>(null)
	const scrollRef = useRef<HTMLDivElement>(null)

	useEffect(() => {
		if (resetKey > 0) {
			setMessages([])
			setPrompt('')
		}
	}, [resetKey])

	useEffect(() => {
		if (scrollRef.current) {
			scrollRef.current.scrollTop = scrollRef.current.scrollHeight
		}
	}, [messages, isLoading])

	const sendMessage = async (text: string) => {
		const trimmed = text.trim()
		if (!trimmed || isLoading) return

		setPrompt('')
		setMessages((prev) => [
			...prev,
			{ role: 'user', content: trimmed, timestamp: formatMessageTime() },
		])
		setIsLoading(true)

		try {
			const data = await api.chatAssistant(trimmed, currentCode, selectedModel)
			setMessages((prev) => [
				...prev,
				{ role: 'assistant', content: data.answer, timestamp: formatMessageTime() },
			])

			const luaCode = extractLuaCode(data.answer)
			if (luaCode) {
				onApplyCode?.(luaCode)
			}
		} catch (error) {
			console.error('AI Error:', error)
			setMessages((prev) => [
				...prev,
				{
					role: 'assistant',
					content: 'Failed to reach AI assistant. Try again.',
					timestamp: formatMessageTime(),
				},
			])
		} finally {
			setIsLoading(false)
		}
	}

	const handleSubmit = async (e?: React.FormEvent) => {
		e?.preventDefault()
		await sendMessage(prompt)
	}

	const handleApplyClick = (codeStr: string, key: string) => {
		onApplyCode?.(codeStr)
		setAppliedKey(key)
		setTimeout(() => setAppliedKey((prev) => (prev === key ? null : prev)), 1600)
	}

	const handleCopyMessage = (content: string, idx: number) => {
		navigator.clipboard?.writeText(content)
		setCopiedIdx(idx)
		setTimeout(() => setCopiedIdx((prev) => (prev === idx ? null : prev)), 1600)
	}

	return (
		<div className="flex-1 min-h-0 flex flex-col w-full overflow-hidden bg-background">
			<div
				ref={scrollRef}
				className="flex-1 overflow-y-auto overflow-x-hidden px-3.5 py-4 space-y-5 w-full custom-scrollbar"
			>
				{messages.length === 0 && !isLoading ? (
					<div className="h-full min-h-[240px] flex flex-col justify-center px-1.5 py-6">
						<div className="h-8 w-8 rounded-xl bg-muted/70 border border-border/60 flex items-center justify-center mb-3 text-foreground/80">
							<Sparkles className="h-4 w-4" />
						</div>
						<p className="text-sm font-medium text-foreground tracking-tight">
							Ask about this {contextLabel}
						</p>
						<p className="text-xs text-muted-foreground mt-1 leading-relaxed">
							Lua suggestions open automatically as an inline diff in the editor.
						</p>
						<div className="mt-4 flex flex-col gap-1.5">
							{QUICK_PROMPTS.map((q) => (
								<button
									key={q}
									type="button"
									onClick={() => sendMessage(q)}
									className="w-full flex items-center justify-between px-3 py-2 rounded-xl border border-border/50 bg-muted/25 hover:bg-muted/60 text-xs text-muted-foreground hover:text-foreground transition-colors text-left"
								>
									<span>{q}</span>
									<ArrowUpRight className="h-3.5 w-3.5 opacity-50" />
								</button>
							))}
						</div>
					</div>
				) : (
					<>
						{messages.map((msg, i) => {
							if (msg.role === 'user') {
								return (
									<div key={i} className="flex justify-end min-w-0">
										<div className="max-w-[85%] rounded-2xl bg-muted/80 dark:bg-muted/70 border border-border/50 px-3.5 py-2 text-xs leading-relaxed text-foreground break-words whitespace-pre-wrap">
											{msg.content}
										</div>
									</div>
								)
							}

							const luaCode = extractLuaCode(msg.content)
							const msgApplyKey = `msg-${i}`

							return (
								<div key={i} className="w-full min-w-0 space-y-1.5">
									<div className="text-xs leading-relaxed min-w-0 overflow-hidden text-foreground/95">
										<ReactMarkdown
											remarkPlugins={[remarkGfm]}
											components={{
												p: ({ children }) => (
													<p className="mb-2 last:mb-0 leading-relaxed break-words whitespace-pre-wrap">
														{children}
													</p>
												),
												ul: ({ children }) => (
													<ul className="list-disc pl-4 mb-2 space-y-1">{children}</ul>
												),
												ol: ({ children }) => (
													<ol className="list-decimal pl-4 mb-2 space-y-1">{children}</ol>
												),
												li: ({ children }) => (
													<li className="text-xs break-words">{children}</li>
												),
												code({ inline, className, children, ...props }: any) {
													const match = /language-(\w+)/.exec(className || '')
													const codeStr = String(children).replace(/\n$/, '')
													const blockKey = `${i}-${codeStr.slice(0, 24)}`
													return !inline && match ? (
														<div className="rounded-xl my-2.5 border border-border/60 bg-[#181818] w-full min-w-0 flex flex-col overflow-hidden">
															<div className="flex items-center justify-between px-3 py-1.5 border-b border-white/[0.08] bg-[#1e1e1e] shrink-0">
																<span className="text-[10.5px] font-mono text-zinc-400">
																	{match[1]}
																</span>
																<button
																	type="button"
																	className="inline-flex items-center gap-1 text-[11px] text-zinc-300 hover:text-white transition-colors"
																	onClick={() => handleApplyClick(codeStr, blockKey)}
																>
																	{appliedKey === blockKey ? (
																		<>
																			<Check className="h-3 w-3 text-emerald-400" />
																			Applied
																		</>
																	) : (
																		'Apply diff'
																	)}
																</button>
															</div>
															<div className="w-full overflow-x-auto">
																<SyntaxHighlighter
																	style={vscDarkPlus}
																	language={match[1]}
																	PreTag="div"
																	customStyle={{
																		margin: 0,
																		padding: '0.65rem 0.75rem',
																		fontSize: '11.5px',
																		background: 'transparent',
																		width: 'max-content',
																		minWidth: '100%',
																	}}
																	{...props}
																>
																	{codeStr}
																</SyntaxHighlighter>
															</div>
														</div>
													) : (
														<code
															className={cn(
																'bg-muted px-1.5 py-0.5 rounded-md font-mono text-[0.9em] break-all whitespace-pre-wrap',
																className
															)}
															{...props}
														>
															{children}
														</code>
													)
												},
											}}
										>
											{msg.content}
										</ReactMarkdown>
									</div>

									{/* Subtle action bar */}
									<div className="flex items-center gap-1 pt-0.5 text-muted-foreground/70">
										<button
											type="button"
											onClick={() => handleCopyMessage(msg.content, i)}
											className="inline-flex items-center justify-center h-6 w-6 rounded-md hover:text-foreground hover:bg-muted/60 transition-colors"
											title="Copy response"
										>
											{copiedIdx === i ? (
												<Check className="h-3 w-3 text-emerald-500" />
											) : (
												<Copy className="h-3 w-3" />
											)}
										</button>
										{luaCode && (
											<button
												type="button"
												onClick={() => handleApplyClick(luaCode, msgApplyKey)}
												className="inline-flex items-center gap-1 h-6 px-1.5 rounded-md text-[11px] hover:text-foreground hover:bg-muted/60 transition-colors"
												title="Apply Lua diff to editor"
											>
												{appliedKey === msgApplyKey ? (
													<>
														<Check className="h-3 w-3 text-emerald-500" />
														<span>Applied</span>
													</>
												) : (
													<>
														<Code2 className="h-3 w-3" />
														<span>Apply diff</span>
													</>
												)}
											</button>
										)}
										<span className="text-[10.5px] tabular-nums ml-auto select-none">
											{msg.timestamp}
										</span>
									</div>
								</div>
							)
						})}
						{isLoading && (
							<div className="flex items-center gap-2 text-xs text-muted-foreground">
								<Loader2 className="h-3.5 w-3.5 animate-spin" />
								<span>Thinking...</span>
							</div>
						)}
					</>
				)}
			</div>

			{/* Floating Composer */}
			<div className="p-3 pt-2 shrink-0 bg-background">
				<form
					onSubmit={handleSubmit}
					className="flex flex-col rounded-2xl border border-border/70 bg-muted/30 focus-within:border-primary/40 focus-within:bg-background focus-within:shadow-xs transition-all"
				>
					<Textarea
						placeholder="Ask to edit or explain..."
						className="min-h-[44px] max-h-32 w-full resize-none border-0 shadow-none focus-visible:ring-0 focus-visible:ring-offset-0 bg-transparent pt-2.5 pb-1 px-3.5 scrollbar-none text-xs leading-relaxed placeholder:text-muted-foreground/70"
						value={prompt}
						onChange={(e) => setPrompt(e.target.value)}
						onKeyDown={(e) => {
							if (e.key === 'Enter' && !e.shiftKey) {
								e.preventDefault()
								handleSubmit()
							}
						}}
					/>
					<div className="flex items-center justify-between gap-2 px-2 pb-2 pt-0.5">
						<Select value={selectedModel} onValueChange={setSelectedModel}>
							<SelectTrigger className="h-7 w-auto max-w-[180px] border-0 bg-transparent hover:bg-muted/70 rounded-xl text-[11px] font-medium text-muted-foreground hover:text-foreground px-2 focus:ring-0 shadow-none">
								<SelectValue />
							</SelectTrigger>
							<SelectContent>
								{AI_MODELS.map((m) => (
									<SelectItem key={m.value} value={m.value} className="text-xs">
										{m.label}
									</SelectItem>
								))}
							</SelectContent>
						</Select>
						<Button
							type="submit"
							size="icon"
							className="h-7 w-7 shrink-0 rounded-full shadow-none"
							disabled={!prompt.trim() || isLoading}
							title="Send (Enter)"
						>
							{isLoading ? (
								<Loader2 className="h-3.5 w-3.5 animate-spin" />
							) : (
								<ArrowUp className="h-3.5 w-3.5" />
							)}
						</Button>
					</div>
				</form>
			</div>
		</div>
	)
}

interface AIAssistantProps {
	currentCode?: string
	onApplyCode?: (code: string) => void
}

export function AIAssistant({ currentCode, onApplyCode }: AIAssistantProps) {
	const [isOpen, setIsOpen] = useState(false)

	return (
		<>
			<div className="absolute bottom-6 right-6 z-40">
				<Button
					onClick={() => setIsOpen(true)}
					size="icon"
					className="h-11 w-11 rounded-full shadow-lg"
				>
					<Sparkles className="h-5 w-5" />
				</Button>
			</div>

			<Sheet open={isOpen} onOpenChange={setIsOpen} modal={false}>
				<SheetContent
					side="right"
					hideOverlay={true}
					showCloseButton={false}
					className="w-[90vw] sm:w-[420px] sm:max-w-none p-0 flex flex-col h-full border-l border-border z-50 bg-background overflow-hidden"
				>
					<SheetHeader className="h-10 px-3 border-b border-border shrink-0 flex flex-row items-center justify-between space-y-0">
						<SheetTitle className="text-xs font-medium">AI Assistant</SheetTitle>
						<Button variant="ghost" size="icon" onClick={() => setIsOpen(false)} className="h-6 w-6 rounded">
							<X className="h-3.5 w-3.5" />
						</Button>
					</SheetHeader>
					<AIAssistantPanel currentCode={currentCode} onApplyCode={onApplyCode} />
				</SheetContent>
			</Sheet>
		</>
	)
}
