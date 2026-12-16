import { useEffect, useRef, useState } from 'react'
import { Bot } from 'lucide-react'
import { useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import { api, type Trigger } from '@/lib/api'
import { TriggerDeleteAllModal } from './TriggerDeleteAllModal'
import {
	AdwListLayout,
	relativeTime,
	truncateDescription,
	type AdwListRowItem,
} from './AdwListLayout'

export function BotManagementPage() {
	const navigate = useNavigate()
	const [triggers, setTriggers] = useState<Trigger[]>([])
	const [loading, setLoading] = useState(true)
	const [searchQuery, setSearchQuery] = useState('')
	const [isDeleteAllOpen, setIsDeleteAllOpen] = useState(false)
	const fileInputRef = useRef<HTMLInputElement>(null)

	useEffect(() => {
		loadTriggers()
	}, [])

	const loadTriggers = async () => {
		try {
			setLoading(true)
			const data = await api.getTriggers()
			setTriggers(data || [])
		} catch (error) {
			console.error('Failed to load triggers:', error)
			toast.error('Failed to load triggers')
		} finally {
			setLoading(false)
		}
	}

	const handleDeleteAll = async () => {
		try {
			setLoading(true)
			setIsDeleteAllOpen(false)
			await api.deleteAllTriggers()
			toast.success('All triggers deleted')
			loadTriggers()
		} catch (error) {
			console.error('Failed to delete all triggers:', error)
			toast.error('Failed to delete all triggers')
		} finally {
			setLoading(false)
		}
	}

	const toggleStatus = async (triggerId: string) => {
		const trigger = triggers.find((t) => t.id === triggerId)
		if (!trigger) return
		try {
			await api.updateTrigger(trigger.id, { ...trigger, is_active: !trigger.is_active })
			loadTriggers()
		} catch (error) {
			toast.error('Failed to update status')
		}
	}

	const handleExport = () => {
		if (triggers.length === 0) {
			toast.error('No triggers to export')
			return
		}
		const dataStr = JSON.stringify(triggers, null, 2)
		const dataUri = 'data:application/json;charset=utf-8,' + encodeURIComponent(dataStr)
		const exportFileDefaultName = `wa-bot-triggers-${new Date().toISOString().split('T')[0]}.json`
		const linkElement = document.createElement('a')
		linkElement.setAttribute('href', dataUri)
		linkElement.setAttribute('download', exportFileDefaultName)
		linkElement.click()
		toast.success('Triggers exported successfully')
	}

	const handleImportClick = () => {
		fileInputRef.current?.click()
	}

	const handleFileImport = async (e: React.ChangeEvent<HTMLInputElement>) => {
		const file = e.target.files?.[0]
		if (!file) return

		const reader = new FileReader()
		reader.onload = async (event) => {
			try {
				const content = event.target?.result as string
				const importedTriggers = JSON.parse(content)
				if (!Array.isArray(importedTriggers)) {
					throw new Error('Invalid format: Expected an array of triggers')
				}

				setLoading(true)
				let successCount = 0
				let failCount = 0

				for (const trigger of importedTriggers) {
					try {
						const { id: _id, created_at: _c, updated_at: _u, ...cleanTrigger } = trigger
						await api.createTrigger(cleanTrigger)
						successCount++
					} catch (err) {
						console.error('Failed to import trigger:', trigger.name, err)
						failCount++
					}
				}

				toast.success(
					`Imported ${successCount} triggers successfully${failCount > 0 ? `. ${failCount} failed.` : ''}`
				)
				loadTriggers()
			} catch (error) {
				console.error('Import error:', error)
				toast.error('Failed to parse import file')
			} finally {
				setLoading(false)
				if (e.target) e.target.value = ''
			}
		}
		reader.readAsText(file)
	}

	const query = searchQuery.trim().toLowerCase()
	const filteredTriggers = triggers.filter((t) => {
		if (!query) return true
		return (
			t.name.toLowerCase().includes(query) ||
			t.pattern.toLowerCase().includes(query) ||
			(t.description || '').toLowerCase().includes(query)
		)
	})

	const rows: AdwListRowItem[] = filteredTriggers.map((trigger) => {
		const desc = truncateDescription(trigger.description)
		const edited = relativeTime(trigger.updated_at || trigger.created_at)
		const subtitle = desc
			? trigger.is_active
				? `${desc} • Updated ${edited}`
				: `${desc} • Paused`
			: trigger.is_active
				? `Updated ${edited}`
				: `Paused • Updated ${edited}`

		return {
			id: trigger.id,
			name: trigger.name,
			badge: trigger.pattern,
			subtitle,
			isActive: trigger.is_active,
			icon: <Bot className='size-4' />,
		}
	})

	return (
		<AdwListLayout
			title='Triggers'
			newLabel='New Trigger'
			totalCount={triggers.length}
			loading={loading}
			loadingText='Loading triggers…'
			searchQuery={searchQuery}
			onSearchQueryChange={setSearchQuery}
			searchPlaceholder='Filter triggers by name, pattern, or description…'
			rows={rows}
			emptyIcon={<Bot className='size-7' />}
			emptyTitle='No Triggers'
			emptyDescription='Create a trigger to automate actions from incoming messages and events.'
			searchEmptyTitle='No Matching Triggers'
			searchEmptyDescription='No triggers match your current search filter.'
			onNew={() => navigate('/triggers/new')}
			onOpenRow={(id) => {
				const trigger = triggers.find((t) => t.id === id)
				navigate('/triggers/' + id, { state: { trigger } })
			}}
			onToggleActive={toggleStatus}
			onDocs={() => navigate('/documentation')}
			onImport={handleImportClick}
			onExport={handleExport}
			onDeleteAll={() => setIsDeleteAllOpen(true)}
		>
			<input
				type='file'
				ref={fileInputRef}
				onChange={handleFileImport}
				accept='.json'
				className='hidden'
			/>
			<TriggerDeleteAllModal
				open={isDeleteAllOpen}
				onOpenChange={setIsDeleteAllOpen}
				onConfirm={handleDeleteAll}
			/>
		</AdwListLayout>
	)
}
