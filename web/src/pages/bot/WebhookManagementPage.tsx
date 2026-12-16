import { useEffect, useRef, useState } from 'react'
import { Webhook as WebhookIcon } from 'lucide-react'
import { useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import { api, type Webhook } from '@/lib/api'
import { WebhookDeleteAllModal } from './WebhookDeleteAllModal'
import {
	AdwListLayout,
	relativeTime,
	truncateDescription,
	type AdwListRowItem,
} from './AdwListLayout'

export function WebhookManagementPage() {
	const navigate = useNavigate()
	const [webhooks, setWebhooks] = useState<Webhook[]>([])
	const [loading, setLoading] = useState(true)
	const [searchQuery, setSearchQuery] = useState('')
	const [isDeleteAllOpen, setIsDeleteAllOpen] = useState(false)
	const fileInputRef = useRef<HTMLInputElement>(null)

	useEffect(() => {
		loadWebhooks()
	}, [])

	const loadWebhooks = async () => {
		try {
			setLoading(true)
			const data = await api.getWebhooks()
			setWebhooks(data || [])
		} catch (error) {
			console.error('Failed to load webhooks:', error)
			toast.error('Failed to load webhooks')
		} finally {
			setLoading(false)
		}
	}

	const handleDeleteAllConfirm = async () => {
		try {
			setLoading(true)
			setIsDeleteAllOpen(false)
			await api.deleteAllWebhooks()
			toast.success('All webhooks purged')
			loadWebhooks()
		} catch (error) {
			toast.error('Failed to purge webhooks')
		} finally {
			setLoading(false)
		}
	}

	const toggleStatus = async (webhookId: string) => {
		const webhook = webhooks.find((w) => w.id === webhookId)
		if (!webhook) return
		try {
			await api.updateWebhook(webhook.id, { ...webhook, is_active: !webhook.is_active })
			loadWebhooks()
		} catch (error) {
			toast.error('Failed to update status')
		}
	}

	const handleExport = () => {
		if (webhooks.length === 0) {
			toast.error('No webhooks to export')
			return
		}
		const dataStr = JSON.stringify(webhooks, null, 2)
		const dataUri = 'data:application/json;charset=utf-8,' + encodeURIComponent(dataStr)
		const exportFileDefaultName = `wa-bot-webhooks-${new Date().toISOString().split('T')[0]}.json`
		const linkElement = document.createElement('a')
		linkElement.setAttribute('href', dataUri)
		linkElement.setAttribute('download', exportFileDefaultName)
		linkElement.click()
		toast.success('Export successful')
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
				const importedWebhooks = JSON.parse(content)
				if (!Array.isArray(importedWebhooks)) throw new Error('Invalid format')

				setLoading(true)
				let count = 0
				for (const webhook of importedWebhooks) {
					try {
						const { id: _id, created_at: _c, updated_at: _u, ...cleanWebhook } = webhook
						await api.createWebhook(cleanWebhook)
						count++
					} catch (err) {
						console.error(err)
					}
				}
				toast.success(`Imported ${count} webhooks`)
				loadWebhooks()
			} catch (error) {
				toast.error('Import failed')
			} finally {
				setLoading(false)
				if (e.target) e.target.value = ''
			}
		}
		reader.readAsText(file)
	}

	const query = searchQuery.trim().toLowerCase()
	const filteredWebhooks = webhooks.filter((webhook) => {
		if (!query) return true
		return (
			webhook.name.toLowerCase().includes(query) ||
			webhook.path.toLowerCase().includes(query) ||
			(webhook.description || '').toLowerCase().includes(query)
		)
	})

	const rows: AdwListRowItem[] = filteredWebhooks.map((webhook) => {
		const desc = truncateDescription(webhook.description)
		const edited = relativeTime(webhook.updated_at || webhook.created_at)
		const subtitle = desc
			? webhook.is_active
				? `${desc} • Updated ${edited}`
				: `${desc} • Paused`
			: webhook.is_active
				? `Updated ${edited}`
				: `Paused • Updated ${edited}`

		return {
			id: webhook.id,
			name: webhook.name,
			badge: `/webhook/${webhook.path.replace(/^\/+/, '')}`,
			subtitle,
			isActive: webhook.is_active,
			icon: <WebhookIcon className='size-4' />,
		}
	})

	return (
		<AdwListLayout
			title='Webhooks'
			newLabel='New Webhook'
			totalCount={webhooks.length}
			loading={loading}
			loadingText='Loading webhooks…'
			searchQuery={searchQuery}
			onSearchQueryChange={setSearchQuery}
			searchPlaceholder='Filter webhooks by name, endpoint path, or description…'
			rows={rows}
			emptyIcon={<WebhookIcon className='size-7' />}
			emptyTitle='No Webhooks'
			emptyDescription='Create an HTTP endpoint to run Lua scripts from external services.'
			searchEmptyTitle='No Matching Webhooks'
			searchEmptyDescription='No webhooks match your current search filter.'
			onNew={() => navigate('/webhooks/new')}
			onOpenRow={(id) => {
				const webhook = webhooks.find((w) => w.id === id)
				navigate('/webhooks/' + id, { state: { webhook } })
			}}
			onToggleActive={toggleStatus}
			onDeliveryLogs={() => navigate('/webhooks/logs')}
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
			<WebhookDeleteAllModal
				open={isDeleteAllOpen}
				onOpenChange={setIsDeleteAllOpen}
				onConfirm={handleDeleteAllConfirm}
			/>
		</AdwListLayout>
	)
}
