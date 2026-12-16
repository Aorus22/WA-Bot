import { useEffect, useRef, useState, type ReactNode } from 'react'
import {
	Activity,
	BookOpen,
	ChevronRight,
	Download,
	Loader2,
	MoreHorizontal,
	Plus,
	Search,
	Trash2,
	Upload,
	X,
} from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import {
	DropdownMenu,
	DropdownMenuContent,
	DropdownMenuItem,
	DropdownMenuSeparator,
	DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { cn } from '@/lib/utils'

export interface AdwListRowItem {
	id: string
	name: string
	badge: string
	subtitle: string
	isActive: boolean
	icon: ReactNode
}

export interface AdwListLayoutProps {
	title: string
	newLabel: string
	totalCount: number
	loading: boolean
	loadingText: string
	searchQuery: string
	onSearchQueryChange: (query: string) => void
	searchPlaceholder: string
	rows: AdwListRowItem[]
	emptyIcon: ReactNode
	emptyTitle: string
	emptyDescription: string
	searchEmptyTitle: string
	searchEmptyDescription: string
	onNew: () => void
	onOpenRow: (id: string) => void
	onToggleActive: (id: string) => void
	onDeliveryLogs?: () => void
	onDocs: () => void
	onImport: () => void
	onExport: () => void
	onDeleteAll: () => void
	children?: ReactNode
}

export function relativeTime(dateStr: string | undefined): string {
	if (!dateStr) return '—'
	const now = Date.now()
	const then = new Date(dateStr).getTime()
	if (isNaN(then)) return '—'
	const diff = now - then
	const seconds = Math.floor(diff / 1000)
	if (seconds < 5) return 'just now'
	if (seconds < 60) return `${seconds}s ago`
	const minutes = Math.floor(seconds / 60)
	if (minutes < 60) return `${minutes}m ago`
	const hours = Math.floor(minutes / 60)
	if (hours < 24) return `${hours}h ago`
	const days = Math.floor(hours / 24)
	if (days < 7) return `${days}d ago`
	if (days < 30) return `${Math.floor(days / 7)}w ago`
	if (days < 365) return `${Math.floor(days / 30)}mo ago`
	return `${Math.floor(days / 365)}y ago`
}

export function truncateDescription(description: string | undefined): string {
	if (!description) return ''
	const clean = description.trim()
	return clean.length > 80 ? clean.slice(0, 80) + '…' : clean
}

export function AdwListLayout({
	title,
	newLabel,
	totalCount,
	loading,
	loadingText,
	searchQuery,
	onSearchQueryChange,
	searchPlaceholder,
	rows,
	emptyIcon,
	emptyTitle,
	emptyDescription,
	searchEmptyTitle,
	searchEmptyDescription,
	onNew,
	onOpenRow,
	onToggleActive,
	onDeliveryLogs,
	onDocs,
	onImport,
	onExport,
	onDeleteAll,
	children,
}: AdwListLayoutProps) {
	const [searchOpen, setSearchOpen] = useState(false)
	const searchInputRef = useRef<HTMLInputElement>(null)

	useEffect(() => {
		const handleKeyDown = (e: KeyboardEvent) => {
			if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'f') {
				e.preventDefault()
				setSearchOpen(true)
				requestAnimationFrame(() => searchInputRef.current?.focus())
			} else if (e.key === 'Escape' && searchOpen) {
				e.preventDefault()
				setSearchOpen(false)
				onSearchQueryChange('')
			}
		}
		window.addEventListener('keydown', handleKeyDown)
		return () => window.removeEventListener('keydown', handleKeyDown)
	}, [searchOpen, onSearchQueryChange])

	const toggleSearch = () => {
		setSearchOpen((prev) => {
			const next = !prev
			if (next) {
				requestAnimationFrame(() => searchInputRef.current?.focus())
			} else {
				onSearchQueryChange('')
			}
			return next
		})
	}

	const closeSearch = () => {
		setSearchOpen(false)
		onSearchQueryChange('')
	}

	const activeRows = rows.filter((r) => r.isActive)
	const pausedRows = rows.filter((r) => !r.isActive)
	const hasQuery = searchQuery.trim().length > 0
	const hasItems = totalCount > 0

	const renderGroup = (label: string, groupRows: AdwListRowItem[]) => {
		if (groupRows.length === 0) return null
		return (
			<section className='space-y-2'>
				<h2 className='px-1 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground'>
					{label} ({groupRows.length})
				</h2>
				<div className='overflow-hidden rounded-xl border border-border/70 bg-card divide-y divide-border/60'>
					{groupRows.map((row) => (
						<div
							key={row.id}
							role='button'
							tabIndex={0}
							onClick={() => onOpenRow(row.id)}
							onKeyDown={(e) => {
								if (e.key === 'Enter' || e.key === ' ') {
									e.preventDefault()
									onOpenRow(row.id)
								}
							}}
							className='group flex items-center gap-3.5 px-4 py-3 cursor-pointer transition-colors hover:bg-accent/40 focus-visible:outline-none focus-visible:bg-accent/50'
						>
							<div
								className={cn(
									'flex size-9 shrink-0 items-center justify-center rounded-lg transition-colors',
									row.isActive
										? 'bg-primary/15 text-primary'
										: 'bg-muted/60 text-muted-foreground'
								)}
							>
								{row.icon}
							</div>

							<div className='min-w-0 flex-1'>
								<div className='flex items-center gap-2 min-w-0'>
									<span className='truncate text-sm font-medium text-foreground'>
										{row.name}
									</span>
									{row.badge && (
										<span
											className={cn(
												'shrink-0 max-w-[220px] truncate rounded px-1.5 py-0.5 font-mono text-[11px]',
												row.isActive
													? 'bg-primary/10 text-primary'
													: 'bg-muted text-muted-foreground'
											)}
										>
											{row.badge}
										</span>
									)}
								</div>
								<p className='mt-0.5 truncate text-xs text-muted-foreground'>
									{row.subtitle}
								</p>
							</div>

							<div className='flex shrink-0 items-center gap-2.5'>
								<div
									onClick={(e) => e.stopPropagation()}
									onKeyDown={(e) => e.stopPropagation()}
									className='flex items-center'
								>
									<Switch
										checked={row.isActive}
										onCheckedChange={() => onToggleActive(row.id)}
										aria-label={`Toggle ${row.name}`}
									/>
								</div>
								<ChevronRight className='size-4 text-muted-foreground/60 transition-transform group-hover:translate-x-0.5 group-hover:text-muted-foreground' />
							</div>
						</div>
					))}
				</div>
			</section>
		)
	}

	return (
		<div className='flex h-full w-full flex-col overflow-hidden bg-background'>
			{children}

			{/* AdwHeaderBar */}
			<header className='grid h-12 shrink-0 grid-cols-[1fr_auto_1fr] items-center gap-2 border-b border-border/70 bg-background/95 px-3 backdrop-blur-sm md:px-4'>
				{/* Left: Primary + New button */}
				<div className='flex items-center justify-start'>
					<Button
						size='sm'
						onClick={onNew}
						className='h-8 gap-1.5 rounded-lg px-3 text-xs font-semibold'
					>
						<Plus className='size-3.5' />
						<span>{newLabel}</span>
					</Button>
				</div>

				{/* Center: Page title + count pill */}
				<div className='flex items-center justify-center gap-2 min-w-0'>
					<h1 className='truncate text-sm font-semibold tracking-tight text-foreground'>
						{title}
					</h1>
					{totalCount > 0 && (
						<span className='inline-flex items-center justify-center rounded-full bg-muted px-2 py-0.5 text-[11px] font-medium tabular-nums text-muted-foreground'>
							{totalCount}
						</span>
					)}
				</div>

				{/* Right: Search toggle + Overflow menu */}
				<div className='flex items-center justify-end gap-1'>
					<Button
						variant='ghost'
						size='icon'
						onClick={toggleSearch}
						aria-label='Toggle search'
						title='Search (Ctrl+F)'
						className={cn(
							'size-8 rounded-lg',
							searchOpen && 'bg-accent text-accent-foreground'
						)}
					>
						<Search className='size-4' />
					</Button>

					<DropdownMenu>
						<DropdownMenuTrigger asChild>
							<Button
								variant='ghost'
								size='icon'
								aria-label='More actions'
								title='More actions'
								className='size-8 rounded-lg'
							>
								<MoreHorizontal className='size-4' />
							</Button>
						</DropdownMenuTrigger>
						<DropdownMenuContent align='end' className='w-48'>
							{onDeliveryLogs && (
								<DropdownMenuItem onClick={onDeliveryLogs}>
									<Activity className='size-4' />
									<span>Delivery Logs</span>
								</DropdownMenuItem>
							)}
							<DropdownMenuItem onClick={onDocs}>
								<BookOpen className='size-4' />
								<span>API Reference</span>
							</DropdownMenuItem>
							<DropdownMenuItem onClick={onImport}>
								<Upload className='size-4' />
								<span>Import JSON</span>
							</DropdownMenuItem>
							<DropdownMenuItem onClick={onExport} disabled={!hasItems}>
								<Download className='size-4' />
								<span>Export All</span>
							</DropdownMenuItem>
							<DropdownMenuSeparator />
							<DropdownMenuItem
								variant='destructive'
								onClick={onDeleteAll}
								disabled={!hasItems}
							>
								<Trash2 className='size-4' />
								<span>Delete All…</span>
							</DropdownMenuItem>
						</DropdownMenuContent>
					</DropdownMenu>
				</div>
			</header>

			{/* Collapsible AdwSearchBar */}
			{searchOpen && (
				<div className='shrink-0 border-b border-border/60 bg-muted/25 px-3 py-2 md:px-4'>
					<div className='mx-auto flex w-full max-w-[700px] items-center gap-2'>
						<div className='relative flex-1'>
							<Search className='pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground' />
							<Input
								ref={searchInputRef}
								value={searchQuery}
								onChange={(e) => onSearchQueryChange(e.target.value)}
								placeholder={searchPlaceholder}
								className='h-8 pl-8 pr-8 text-xs bg-background'
							/>
							{hasQuery && (
								<button
									type='button'
									onClick={() => {
										onSearchQueryChange('')
										searchInputRef.current?.focus()
									}}
									aria-label='Clear search'
									className='absolute right-2 top-1/2 -translate-y-1/2 rounded p-0.5 text-muted-foreground hover:bg-accent hover:text-foreground'
								>
									<X className='size-3.5' />
								</button>
							)}
						</div>
						<Button
							variant='ghost'
							size='icon'
							onClick={closeSearch}
							aria-label='Close search'
							className='size-8 shrink-0 rounded-lg text-muted-foreground hover:text-foreground'
						>
							<X className='size-4' />
						</Button>
					</div>
				</div>
			)}

			{/* Main Content Area: Borderless StatusPage / Loading OR Clamped Boxed List */}
			{loading ? (
				<div className='flex flex-1 min-h-0 flex-col items-center justify-center gap-2.5 px-6 text-center'>
					<Loader2 className='size-5 animate-spin text-muted-foreground' />
					<p className='text-sm text-muted-foreground'>{loadingText}</p>
				</div>
			) : rows.length === 0 ? (
				<div className='flex flex-1 min-h-0 flex-col items-center justify-center px-6 py-10 text-center'>
					<div className='mb-4 flex size-16 items-center justify-center rounded-full bg-muted/60 text-muted-foreground'>
						{hasQuery ? <Search className='size-7' /> : emptyIcon}
					</div>
					<h2 className='text-lg font-semibold tracking-tight text-foreground'>
						{hasQuery ? searchEmptyTitle : emptyTitle}
					</h2>
					<p className='mt-1.5 max-w-sm text-sm text-muted-foreground'>
						{hasQuery ? searchEmptyDescription : emptyDescription}
					</p>
					{hasQuery ? (
						<Button
							variant='secondary'
							size='sm'
							onClick={() => onSearchQueryChange('')}
							className='mt-5 rounded-full px-5'
						>
							Clear Search
						</Button>
					) : (
						<Button
							size='sm'
							onClick={onNew}
							className='mt-5 gap-1.5 rounded-full px-5 font-semibold'
						>
							<Plus className='size-4' />
							<span>{newLabel}</span>
						</Button>
					)}
				</div>
			) : (
				<div className='flex-1 min-h-0 overflow-y-auto'>
					<div className='mx-auto w-full max-w-[700px] space-y-6 px-4 py-6 pb-20 md:px-6 md:py-8 md:pb-10'>
						{renderGroup('ACTIVE', activeRows)}
						{renderGroup('PAUSED', pausedRows)}
					</div>
				</div>
			)}
		</div>
	)
}
