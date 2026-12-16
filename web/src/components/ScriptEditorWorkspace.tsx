import React, { useState, useRef, useEffect, useCallback } from 'react'
import {
	ArrowLeft,
	Save,
	Play,
	Check,
	X,
	Loader2,
	FileCode,
	PanelLeft,
	PanelRight,
	Plus,
	Trash2,
	ChevronUp,
	ChevronDown,
	Sparkles,
	Terminal,
} from 'lucide-react'
import Editor, { DiffEditor } from '@monaco-editor/react'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { AIAssistantPanel } from '@/components/AIAssistant'
import { useIsMobile } from '@/hooks/use-mobile'

export type ConsoleLogEntry = {
	time: string
	type: 'info' | 'success' | 'error' | 'invoke' | 'print'
	message: string
}

export type RightSidebarTab = 'ai' | 'debug'

export function formatTimeAgo(dateStr?: string): string {
	if (!dateStr) return ''
	const now = Date.now()
	const then = new Date(dateStr).getTime()
	const diffMs = now - then
	const diffSec = Math.floor(diffMs / 1000)
	const diffMin = Math.floor(diffSec / 60)
	const diffHour = Math.floor(diffMin / 60)
	const diffDay = Math.floor(diffHour / 24)
	const diffWeek = Math.floor(diffDay / 7)
	const diffMonth = Math.floor(diffDay / 30)

	if (diffSec < 60) return 'just now'
	if (diffMin < 60) return `${diffMin}m ago`
	if (diffHour < 24) return `${diffHour}h ago`
	if (diffDay < 7) return `${diffDay}d ago`
	if (diffWeek < 5) return `${diffWeek}w ago`
	return `${diffMonth}mo ago`
}

export function formatTimestamp(date: Date): string {
	return date.toLocaleTimeString('en-US', {
		hour12: false,
		hour: '2-digit',
		minute: '2-digit',
		second: '2-digit',
	})
}

interface ScriptEditorWorkspaceProps {
	title: string
	sectionLabel: string
	editedLabel?: string
	isActive?: boolean
	script: string
	onScriptChange: (value: string) => void
	onBack: () => void
	onSave: () => void
	isSaving: boolean
	configContent: React.ReactNode
	debugInputContent: React.ReactNode
	consoleLogs: ConsoleLogEntry[]
	onClearLogs: () => void
	onRunTest: () => void
	isTesting: boolean
	fileName?: string
	aiContextLabel?: string
}

export function ScriptEditorWorkspace({
	title,
	sectionLabel,
	editedLabel,
	script,
	onScriptChange,
	onBack,
	onSave,
	isSaving,
	configContent,
	debugInputContent,
	consoleLogs,
	onClearLogs,
	onRunTest,
	isTesting,
	fileName = 'handler.lua',
	aiContextLabel = 'script',
}: ScriptEditorWorkspaceProps) {
	const isMobileView = useIsMobile()

	const [isLeftOpen, setIsLeftOpen] = useState(true)
	const [isRightOpen, setIsRightOpen] = useState(true)
	const [rightTab, setRightTab] = useState<RightSidebarTab>('ai')
	const [leftWidth, setLeftWidth] = useState(272)
	const [rightWidth, setRightWidth] = useState(356)
	const [aiResetKey, setAiResetKey] = useState(0)

	const [mobileTab, setMobileTab] = useState<'config' | 'script' | 'debug' | 'ai'>('script')

	const [proposedCode, setProposedCode] = useState<string | null>(null)
	const diffEditorRef = useRef<any>(null)
	const logsEndRef = useRef<HTMLDivElement>(null)

	const draggingRef = useRef<'left' | 'right' | null>(null)
	const startXRef = useRef(0)
	const startWidthRef = useRef(0)

	useEffect(() => {
		logsEndRef.current?.scrollIntoView({ behavior: 'smooth' })
	}, [consoleLogs])

	useEffect(() => {
		const onKeyDown = (e: KeyboardEvent) => {
			if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
				e.preventDefault()
				if (!isSaving) onSave()
			}
		}
		window.addEventListener('keydown', onKeyDown)
		return () => window.removeEventListener('keydown', onKeyDown)
	}, [onSave, isSaving])

	useEffect(() => {
		const onMouseMove = (e: MouseEvent) => {
			if (!draggingRef.current) return
			const dx = e.clientX - startXRef.current
			if (draggingRef.current === 'left') {
				setLeftWidth(Math.min(420, Math.max(220, startWidthRef.current + dx)))
			} else {
				setRightWidth(Math.min(560, Math.max(280, startWidthRef.current - dx)))
			}
		}
		const onMouseUp = () => {
			if (!draggingRef.current) return
			draggingRef.current = null
			document.body.style.cursor = ''
			document.body.style.userSelect = ''
		}
		window.addEventListener('mousemove', onMouseMove)
		window.addEventListener('mouseup', onMouseUp)
		return () => {
			window.removeEventListener('mousemove', onMouseMove)
			window.removeEventListener('mouseup', onMouseUp)
		}
	}, [])

	const startResize = useCallback(
		(side: 'left' | 'right', e: React.MouseEvent) => {
			e.preventDefault()
			draggingRef.current = side
			startXRef.current = e.clientX
			startWidthRef.current = side === 'left' ? leftWidth : rightWidth
			document.body.style.cursor = 'col-resize'
			document.body.style.userSelect = 'none'
		},
		[leftWidth, rightWidth]
	)

	const handleQuickRun = () => {
		if (isMobileView) {
			setMobileTab('debug')
		} else {
			setIsRightOpen(true)
			setRightTab('debug')
		}
		onRunTest()
	}

	const handleAcceptChange = () => {
		if (proposedCode !== null) {
			onScriptChange(proposedCode)
			setProposedCode(null)
		}
	}

	const handleRejectChange = () => setProposedCode(null)

	const renderDebugPanel = () => (
		<div className="flex-1 min-h-0 flex flex-col overflow-hidden bg-background">
			{/* Top: Test input */}
			<div className="shrink-0 p-3 border-b border-border space-y-2.5">{debugInputContent}</div>

			{/* Bottom: Output console */}
			<div className="flex-1 min-h-0 flex flex-col bg-[#181818] text-zinc-300">
				<div className="h-7 px-3 border-b border-white/[0.06] flex items-center justify-between shrink-0">
					<span className="text-[11px] font-medium text-zinc-400">Output</span>
					{isTesting && <Loader2 className="h-3 w-3 animate-spin text-zinc-400" />}
				</div>
				<div className="flex-1 overflow-y-auto px-3 py-2.5 font-mono text-[11.5px] leading-[1.6] space-y-1 custom-scrollbar">
					{consoleLogs.length === 0 && (
						<div className="text-zinc-500">No output.</div>
					)}
					{consoleLogs.map((log, i) => (
						<div key={i} className="flex gap-2 items-baseline">
							<span className="text-zinc-600 shrink-0 tabular-nums select-none text-[10.5px]">
								{log.time}
							</span>
							<span
								className={cn(
									'shrink-0 text-[10.5px]',
									log.type === 'info' && 'text-zinc-400',
									log.type === 'success' && 'text-emerald-400',
									log.type === 'error' && 'text-rose-400',
									log.type === 'invoke' && 'text-amber-400',
									log.type === 'print' && 'text-sky-300'
								)}
							>
								{log.type}
							</span>
							<span className="text-zinc-200 break-words whitespace-pre-wrap min-w-0">
								{log.message}
							</span>
						</div>
					))}
					<div ref={logsEndRef} />
				</div>
			</div>
		</div>
	)

	const renderEditorPane = () => (
		<div className="flex-1 min-w-0 min-h-0 flex flex-col bg-[#1e1e1e] overflow-hidden">
			{/* VS Code Editor Tab Strip */}
			<div className="h-9 bg-[#181818] border-b border-white/[0.08] flex items-center justify-between shrink-0 select-none">
				<div className="flex items-center h-full min-w-0">
					<div className="h-full px-3.5 bg-[#1e1e1e] border-r border-white/[0.08] border-t-2 border-t-primary flex items-center gap-2 text-xs font-mono text-zinc-200">
						<FileCode className="h-3.5 w-3.5 text-zinc-400 shrink-0" />
						<span className="truncate">{fileName}</span>
						{proposedCode !== null && (
							<span className="text-[10px] font-sans text-amber-400 ml-1">Diff</span>
						)}
					</div>
				</div>

				<div className="flex items-center gap-1 pr-2 shrink-0">
					{proposedCode !== null ? (
						<>
							<Button
								type="button"
								size="icon"
								variant="ghost"
								className="h-6 w-6 rounded text-zinc-400 hover:text-zinc-100 hover:bg-white/[0.08]"
								onClick={() => diffEditorRef.current?.goToDiff('previous')}
								title="Previous change"
							>
								<ChevronUp className="h-3.5 w-3.5" />
							</Button>
							<Button
								type="button"
								size="icon"
								variant="ghost"
								className="h-6 w-6 rounded text-zinc-400 hover:text-zinc-100 hover:bg-white/[0.08]"
								onClick={() => diffEditorRef.current?.goToDiff('next')}
								title="Next change"
							>
								<ChevronDown className="h-3.5 w-3.5" />
							</Button>
							<div className="w-px h-3.5 bg-white/10 mx-1" />
							<Button
								type="button"
								size="xs"
								variant="ghost"
								className="h-6 px-2 rounded text-[11px] text-zinc-400 hover:text-rose-400 hover:bg-white/[0.06]"
								onClick={handleRejectChange}
							>
								Reject
							</Button>
							<Button
								type="button"
								size="xs"
								className="h-6 px-2.5 rounded text-[11px] font-medium gap-1"
								onClick={handleAcceptChange}
							>
								<Check className="h-3 w-3" />
								Accept
							</Button>
						</>
					) : (
						<Button
							type="button"
							size="xs"
							variant="ghost"
							className="h-6 px-2 rounded text-[11px] font-medium text-zinc-400 hover:text-zinc-100 hover:bg-white/[0.08] gap-1.5"
							onClick={handleQuickRun}
							disabled={isTesting}
							title="Run in Debug panel"
						>
							{isTesting ? (
								<Loader2 className="h-3 w-3 animate-spin" />
							) : (
								<Play className="h-3 w-3" />
							)}
							Run
						</Button>
					)}
				</div>
			</div>

			{/* Monaco Editor */}
			<div className="flex-1 min-h-0 relative">
				{proposedCode !== null ? (
					<DiffEditor
						height="100%"
						original={script}
						modified={proposedCode}
						language="lua"
						theme="vs-dark"
						onMount={(editor) => {
							diffEditorRef.current = editor
							editor.getModifiedEditor().updateOptions({ readOnly: false })
							editor.getModifiedEditor().onDidChangeModelContent(() => {
								setProposedCode(editor.getModifiedEditor().getValue())
							})
						}}
						options={{
							renderSideBySide: false,
							readOnly: false,
							fontSize: isMobileView ? 12 : 13,
							lineHeight: 20,
							automaticLayout: true,
							minimap: { enabled: false },
							scrollBeyondLastLine: false,
							useInlineViewWhenSpaceIsLimited: true,
							renderOverviewRuler: false,
							padding: { top: 12, bottom: 12 },
						}}
					/>
				) : (
					<Editor
						height="100%"
						defaultLanguage="lua"
						theme="vs-dark"
						value={script}
						onChange={(val) => onScriptChange(val || '')}
						options={{
							minimap: { enabled: false },
							fontSize: isMobileView ? 12 : 13,
							lineHeight: 20,
							lineNumbers: 'on',
							roundedSelection: false,
							scrollBeyondLastLine: false,
							automaticLayout: true,
							overviewRulerBorder: false,
							padding: { top: 12, bottom: 12 },
							fixedOverflowWidgets: true,
						}}
					/>
				)}
			</div>
		</div>
	)

	return (
		<div className="h-full w-full flex flex-col min-h-0 bg-background overflow-hidden">
			{/* ─── Top Bar (VS Code style, 40px flush) ─── */}
			<header className="h-10 shrink-0 px-2.5 border-b border-border bg-background flex items-center justify-between gap-3">
				{/* Left: Back + Breadcrumb */}
				<div className="flex items-center gap-1.5 min-w-0">
					<Button
						type="button"
						variant="ghost"
						size="icon"
						onClick={onBack}
						className="h-7 w-7 rounded text-muted-foreground hover:text-foreground shrink-0"
						title="Back"
					>
						<ArrowLeft className="h-4 w-4" />
					</Button>

					<nav className="flex items-center gap-1.5 text-xs min-w-0">
						<button
							type="button"
							onClick={onBack}
							className="text-muted-foreground hover:text-foreground transition-colors shrink-0"
						>
							{sectionLabel}
						</button>
						<span className="text-muted-foreground/50 shrink-0">/</span>
						<span className="font-medium text-foreground truncate">{title}</span>
						{editedLabel && (
							<span className="hidden lg:inline text-[11px] text-muted-foreground/70 ml-2 shrink-0">
								{editedLabel}
							</span>
						)}
					</nav>
				</div>

				{/* Right: Minimal IDE layout toggles + Save */}
				<div className="flex items-center gap-1.5 shrink-0">
					{!isMobileView && (
						<>
							<Button
								type="button"
								variant="ghost"
								size="icon"
								onClick={() => setIsLeftOpen((prev) => !prev)}
								className={cn(
									'h-7 w-7 rounded',
									isLeftOpen ? 'text-foreground bg-muted/70' : 'text-muted-foreground hover:text-foreground'
								)}
								title="Toggle Left Sidebar"
							>
								<PanelLeft className="h-4 w-4" />
							</Button>
							<Button
								type="button"
								variant="ghost"
								size="icon"
								onClick={() => setIsRightOpen((prev) => !prev)}
								className={cn(
									'h-7 w-7 rounded',
									isRightOpen ? 'text-foreground bg-muted/70' : 'text-muted-foreground hover:text-foreground'
								)}
								title="Toggle Right Sidebar (AI / Debug)"
							>
								<PanelRight className="h-4 w-4" />
							</Button>
							<div className="h-4 w-px bg-border mx-1" />
						</>
					)}

					<Button
						type="button"
						size="xs"
						className="h-7 px-3 rounded-md text-xs font-medium gap-1.5 shadow-none"
						onClick={onSave}
						disabled={isSaving}
					>
						{isSaving ? (
							<Loader2 className="h-3.5 w-3.5 animate-spin" />
						) : (
							<Save className="h-3.5 w-3.5" />
						)}
						Save
					</Button>
				</div>
			</header>

			{/* ─── Body ─── */}
			{isMobileView ? (
				<div className="flex-1 min-h-0 flex flex-col overflow-hidden">
					<div className="shrink-0 flex border-b border-border bg-background">
						{(
							[
								{ id: 'config', label: 'Config' },
								{ id: 'script', label: 'Script' },
								{ id: 'debug', label: 'Debug' },
								{ id: 'ai', label: 'AI' },
							] as const
						).map(({ id, label }) => (
							<button
								key={id}
								type="button"
								onClick={() => setMobileTab(id)}
								className={cn(
									'flex-1 h-9 text-xs font-medium border-b-2 transition-colors',
									mobileTab === id
										? 'border-primary text-foreground'
										: 'border-transparent text-muted-foreground'
								)}
							>
								{label}
							</button>
						))}
					</div>

					<div className="flex-1 min-h-0 flex flex-col overflow-hidden">
						{mobileTab === 'config' && (
							<div className="flex-1 min-h-0 overflow-y-auto p-4 space-y-3.5">{configContent}</div>
						)}
						{mobileTab === 'script' && renderEditorPane()}
						{mobileTab === 'debug' && renderDebugPanel()}
						{mobileTab === 'ai' && (
							<AIAssistantPanel
								currentCode={script}
								onApplyCode={(code) => {
									setProposedCode(code)
									setMobileTab('script')
								}}
								resetKey={aiResetKey}
								contextLabel={aiContextLabel}
							/>
						)}
					</div>
				</div>
			) : (
				<div className="flex-1 min-h-0 flex p-2 bg-muted/30 overflow-hidden">
					{/* ─── Left Island: Form ─── */}
					{isLeftOpen && (
						<>
							<aside
								style={{ width: `${leftWidth}px` }}
								className="shrink-0 h-full min-h-0 flex flex-col bg-background rounded-xl border border-border/60 shadow-2xs overflow-hidden"
							>
								<div className="flex-1 min-h-0 overflow-y-auto px-3.5 py-3.5 space-y-3.5 custom-scrollbar">
									{configContent}
								</div>
							</aside>

							{/* Draggable Gutter */}
							<div
								role="separator"
								aria-orientation="vertical"
								onMouseDown={(e) => startResize('left', e)}
								className="w-2 shrink-0 cursor-col-resize group flex items-center justify-center select-none"
							>
								<div className="w-0.5 h-8 rounded-full bg-transparent group-hover:bg-primary/50 group-active:bg-primary transition-colors" />
							</div>
						</>
					)}

					{/* ─── Center Island: Code Editor ─── */}
					<main className="flex-1 min-w-0 h-full min-h-0 flex flex-col rounded-xl border border-border/60 shadow-2xs overflow-hidden">
						{renderEditorPane()}
					</main>

					{/* ─── Right Island: Sidebar (AI | Debug) ─── */}
					{isRightOpen && (
						<>
							{/* Draggable Gutter */}
							<div
								role="separator"
								aria-orientation="vertical"
								onMouseDown={(e) => startResize('right', e)}
								className="w-2 shrink-0 cursor-col-resize group flex items-center justify-center select-none"
							>
								<div className="w-0.5 h-8 rounded-full bg-transparent group-hover:bg-primary/50 group-active:bg-primary transition-colors" />
							</div>

							<aside
								style={{ width: `${rightWidth}px` }}
								className="shrink-0 h-full min-h-0 flex flex-col bg-background rounded-xl border border-border/60 shadow-2xs overflow-hidden"
							>
								{/* Modern Rounded-Top Tab Header */}
								<div className="h-10 px-2 pt-1.5 border-b border-border/60 bg-muted/30 flex items-end justify-between shrink-0 select-none">
									<div className="flex items-end gap-1 h-full">
										<button
											type="button"
											onClick={() => setRightTab('ai')}
											className={cn(
												'h-8 px-3 text-xs font-medium rounded-t-lg border flex items-center gap-1.5 transition-colors',
												rightTab === 'ai'
													? 'bg-background text-foreground border-border/60 border-b-background -mb-px shadow-2xs'
													: 'border-transparent text-muted-foreground hover:text-foreground hover:bg-muted/60'
											)}
										>
											<Sparkles className="h-3.5 w-3.5" />
											AI
										</button>
										<button
											type="button"
											onClick={() => setRightTab('debug')}
											className={cn(
												'h-8 px-3 text-xs font-medium rounded-t-lg border flex items-center gap-1.5 transition-colors',
												rightTab === 'debug'
													? 'bg-background text-foreground border-border/60 border-b-background -mb-px shadow-2xs'
													: 'border-transparent text-muted-foreground hover:text-foreground hover:bg-muted/60'
											)}
										>
											<Terminal className="h-3.5 w-3.5" />
											Debug
										</button>
									</div>

									<div className="flex items-center gap-0.5 pb-1">
										{rightTab === 'ai' ? (
											<Button
												type="button"
												variant="ghost"
												size="icon"
												className="h-7 w-7 rounded-lg text-muted-foreground hover:text-foreground hover:bg-muted/70"
												onClick={() => setAiResetKey((k) => k + 1)}
												title="New chat"
											>
												<Plus className="h-3.5 w-3.5" />
											</Button>
										) : (
											<Button
												type="button"
												variant="ghost"
												size="icon"
												className="h-7 w-7 rounded-lg text-muted-foreground hover:text-foreground hover:bg-muted/70"
												onClick={onClearLogs}
												title="Clear output"
											>
												<Trash2 className="h-3.5 w-3.5" />
											</Button>
										)}
										<Button
											type="button"
											variant="ghost"
											size="icon"
											className="h-7 w-7 rounded-lg text-muted-foreground hover:text-foreground hover:bg-muted/70"
											onClick={() => setIsRightOpen(false)}
											title="Close panel"
										>
											<X className="h-3.5 w-3.5" />
										</Button>
									</div>
								</div>

								{/* Keep both panels mounted so switching tabs preserves state */}
								<div className={cn('flex-1 min-h-0 flex flex-col', rightTab !== 'ai' && 'hidden')}>
									<AIAssistantPanel
										currentCode={script}
										onApplyCode={(code) => setProposedCode(code)}
										resetKey={aiResetKey}
										contextLabel={aiContextLabel}
									/>
								</div>
								<div className={cn('flex-1 min-h-0 flex flex-col', rightTab !== 'debug' && 'hidden')}>
									{renderDebugPanel()}
								</div>
							</aside>
						</>
					)}
				</div>
			)}
		</div>
	)
}
