import { useEffect, useRef, useState } from 'react'
import { Clock } from 'lucide-react'
import { useNavigate } from 'react-router-dom'
import { toast } from 'sonner'
import { api, type CronJob } from '@/lib/api'
import { CronDeleteAllModal } from './CronDeleteAllModal'
import {
	AdwListLayout,
	relativeTime,
	truncateDescription,
	type AdwListRowItem,
} from './AdwListLayout'

export function CronManagementPage() {
	const navigate = useNavigate()
	const [jobs, setJobs] = useState<CronJob[]>([])
	const [loading, setLoading] = useState(true)
	const [searchQuery, setSearchQuery] = useState('')
	const [isDeleteAllOpen, setIsDeleteAllOpen] = useState(false)
	const fileInputRef = useRef<HTMLInputElement>(null)

	useEffect(() => {
		loadJobs()
	}, [])

	const loadJobs = async () => {
		try {
			setLoading(true)
			const data = await api.getCronJobs()
			setJobs(data || [])
		} catch (error) {
			console.error('Failed to load cron jobs:', error)
			toast.error('Failed to load cron jobs')
		} finally {
			setLoading(false)
		}
	}

	const handleDeleteAllConfirm = async () => {
		try {
			setLoading(true)
			setIsDeleteAllOpen(false)
			await api.deleteAllCronJobs()
			toast.success('All scheduled jobs purged')
			loadJobs()
		} catch (error) {
			toast.error('Failed to purge jobs')
		} finally {
			setLoading(false)
		}
	}

	const toggleStatus = async (jobId: string) => {
		const job = jobs.find((j) => j.id === jobId)
		if (!job) return
		try {
			await api.updateCronJob(job.id, { ...job, is_active: !job.is_active })
			loadJobs()
		} catch (error) {
			toast.error('Failed to update status')
		}
	}

	const handleExport = () => {
		if (jobs.length === 0) {
			toast.error('No jobs to export')
			return
		}
		const dataStr = JSON.stringify(jobs, null, 2)
		const dataUri = 'data:application/json;charset=utf-8,' + encodeURIComponent(dataStr)
		const exportFileDefaultName = `wa-bot-cron-jobs-${new Date().toISOString().split('T')[0]}.json`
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
				const importedJobs = JSON.parse(content)
				if (!Array.isArray(importedJobs)) throw new Error('Invalid format')

				setLoading(true)
				let count = 0
				for (const job of importedJobs) {
					try {
						const { id: _id, created_at: _c, updated_at: _u, ...cleanJob } = job
						await api.createCronJob(cleanJob)
						count++
					} catch (err) {
						console.error(err)
					}
				}
				toast.success(`Imported ${count} jobs`)
				loadJobs()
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
	const filteredJobs = jobs.filter((job) => {
		if (!query) return true
		return (
			job.name.toLowerCase().includes(query) ||
			job.schedule.toLowerCase().includes(query) ||
			(job.description || '').toLowerCase().includes(query)
		)
	})

	const rows: AdwListRowItem[] = filteredJobs.map((job) => {
		const desc = truncateDescription(job.description)
		const edited = relativeTime(job.updated_at || job.created_at)
		const subtitle = desc
			? job.is_active
				? `${desc} • Updated ${edited}`
				: `${desc} • Paused`
			: job.is_active
				? `Updated ${edited}`
				: `Paused • Updated ${edited}`

		return {
			id: job.id,
			name: job.name,
			badge: job.schedule,
			subtitle,
			isActive: job.is_active,
			icon: <Clock className='size-4' />,
		}
	})

	return (
		<AdwListLayout
			title='Cron Jobs'
			newLabel='New Job'
			totalCount={jobs.length}
			loading={loading}
			loadingText='Loading cron jobs…'
			searchQuery={searchQuery}
			onSearchQueryChange={setSearchQuery}
			searchPlaceholder='Filter cron jobs by name, schedule, or description…'
			rows={rows}
			emptyIcon={<Clock className='size-7' />}
			emptyTitle='No Cron Jobs'
			emptyDescription='Create your first scheduled job to run Lua scripts automatically.'
			searchEmptyTitle='No Matching Jobs'
			searchEmptyDescription='No cron jobs match your current search filter.'
			onNew={() => navigate('/cron/new')}
			onOpenRow={(id) => {
				const job = jobs.find((j) => j.id === id)
				navigate('/cron/' + id, { state: { job } })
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
			<CronDeleteAllModal
				open={isDeleteAllOpen}
				onOpenChange={setIsDeleteAllOpen}
				onConfirm={handleDeleteAllConfirm}
			/>
		</AdwListLayout>
	)
}
