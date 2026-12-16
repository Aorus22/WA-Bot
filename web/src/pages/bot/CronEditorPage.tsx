import { useState, useEffect } from 'react'
import { Play, Loader2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { Switch } from '@/components/ui/switch'
import { api, type CronJob } from '@/lib/api'
import { toast } from 'sonner'
import { useNavigate, useLocation } from 'react-router-dom'
import {
	ScriptEditorWorkspace,
	formatTimeAgo,
	formatTimestamp,
	type ConsoleLogEntry,
} from '@/components/ScriptEditorWorkspace'

const SCHEDULE_PRESETS = [
	{ label: '5m', expr: '*/5 * * * *' },
	{ label: '1h', expr: '0 * * * *' },
	{ label: 'Daily', expr: '0 8 * * *' },
	{ label: 'Weekly', expr: '0 9 * * 1' },
]

export function CronEditorPage() {
	const navigate = useNavigate()
	const location = useLocation()
	const jobFromNav = (location.state as any)?.job as CronJob | undefined

	const handleBack = () => {
		if (window.history.length > 1) {
			navigate(-1)
		} else {
			navigate('/cron')
		}
	}

	const [formData, setFormData] = useState<Partial<CronJob>>({
		name: '',
		schedule: '0 * * * *',
		script: `-- Scheduled Task\nprint("Executing sequence: " .. os.date())\nsend_text("628123456789@s.whatsapp.net", "Automatic scheduled broadcast")`,
		is_active: true,
	})
	const [isSaving, setIsSaving] = useState(false)
	const [isTesting, setIsTesting] = useState(false)
	const [consoleLogs, setConsoleLogs] = useState<ConsoleLogEntry[]>([
		{ time: formatTimestamp(new Date()), type: 'info', message: 'Ready. Click Run to simulate this cron job.' },
	])

	useEffect(() => {
		if (jobFromNav) {
			setFormData(jobFromNav)
		}
	}, [jobFromNav])

	const handleSave = async () => {
		if (!formData.name || !formData.schedule || !formData.script) {
			toast.error('Please fill in all required fields')
			return
		}
		try {
			setIsSaving(true)
			if (formData.id) {
				await api.updateCronJob(formData.id, formData as CronJob)
				toast.success('Cron job updated successfully')
			} else {
				await api.createCronJob(formData as CronJob)
				toast.success('Cron job created successfully')
			}
			handleBack()
		} catch {
			toast.error('Failed to save cron job')
		} finally {
			setIsSaving(false)
		}
	}

	const handleTest = async () => {
		try {
			setIsTesting(true)
			setConsoleLogs((prev) => [
				...prev,
				{
					time: formatTimestamp(new Date()),
					type: 'invoke',
					message: `Running cron simulation (${formData.schedule || 'manual'})...`,
				},
			])

			const result = await api.testCronJob(formData.script || '')

			if (result.logs?.length > 0) {
				result.logs.forEach((log: string) => {
					setConsoleLogs((prev) => [
						...prev,
						{ time: formatTimestamp(new Date()), type: 'print', message: log },
					])
				})
			}

			if (result.error) {
				setConsoleLogs((prev) => [
					...prev,
					{ time: formatTimestamp(new Date()), type: 'error', message: result.error },
				])
			} else {
				setConsoleLogs((prev) => [
					...prev,
					{
						time: formatTimestamp(new Date()),
						type: 'success',
						message: 'Execution finished successfully.',
					},
				])
			}
		} catch (error: any) {
			setConsoleLogs((prev) => [
				...prev,
				{
					time: formatTimestamp(new Date()),
					type: 'error',
					message: error.message || 'Execution failed',
				},
			])
		} finally {
			setIsTesting(false)
		}
	}

	return (
		<ScriptEditorWorkspace
			title={formData.name || 'Untitled Cron Job'}
			sectionLabel="Cron"
			editedLabel={formData.updated_at ? `Edited ${formatTimeAgo(formData.updated_at)}` : undefined}
			isActive={formData.is_active ?? true}
			script={formData.script || ''}
			onScriptChange={(val) => setFormData((prev) => ({ ...prev, script: val }))}
			onBack={handleBack}
			onSave={handleSave}
			isSaving={isSaving}
			consoleLogs={consoleLogs}
			onClearLogs={() => setConsoleLogs([])}
			onRunTest={handleTest}
			isTesting={isTesting}
			fileName="cron.lua"
			aiContextLabel="cron script"
			configContent={
				<>
					<div className="flex items-center justify-between pb-3 border-b border-border/60">
						<Label htmlFor="cron-active" className="text-xs font-medium text-foreground">
							Enabled
						</Label>
						<Switch
							id="cron-active"
							checked={formData.is_active ?? true}
							onCheckedChange={(checked) => setFormData((prev) => ({ ...prev, is_active: checked }))}
						/>
					</div>

					<div className="space-y-1.5">
						<Label className="text-xs font-medium text-muted-foreground">Name</Label>
						<Input
							placeholder="e.g., Daily Broadcast"
							value={formData.name || ''}
							onChange={(e) => setFormData((prev) => ({ ...prev, name: e.target.value }))}
							className="h-8 rounded-md text-xs"
						/>
					</div>

					<div className="space-y-1.5">
						<div className="flex items-center justify-between">
							<Label className="text-xs font-medium text-muted-foreground">Schedule</Label>
							<div className="flex items-center gap-1.5">
								{SCHEDULE_PRESETS.map((preset) => (
									<button
										key={preset.expr}
										type="button"
										onClick={() => setFormData((prev) => ({ ...prev, schedule: preset.expr }))}
										className="text-[11px] text-muted-foreground hover:text-foreground transition-colors"
									>
										{preset.label}
									</button>
								))}
							</div>
						</div>
						<Input
							placeholder="0 * * * *"
							value={formData.schedule || ''}
							onChange={(e) => setFormData((prev) => ({ ...prev, schedule: e.target.value }))}
							className="h-8 rounded-md text-xs font-mono"
						/>
					</div>

					<div className="space-y-1.5">
						<Label className="text-xs font-medium text-muted-foreground">Description</Label>
						<Textarea
							placeholder="Optional description..."
							value={formData.description || ''}
							onChange={(e) => setFormData((prev) => ({ ...prev, description: e.target.value }))}
							className="resize-none min-h-[76px] rounded-md text-xs"
							rows={3}
						/>
					</div>
				</>
			}
			debugInputContent={
				<>
					<div className="flex items-center justify-between">
						<span className="text-xs font-medium text-muted-foreground">Simulation</span>
						<Button
							type="button"
							variant="secondary"
							size="xs"
							className="h-7 px-2.5 rounded-md text-xs font-medium gap-1.5"
							onClick={handleTest}
							disabled={isTesting}
						>
							{isTesting ? (
								<Loader2 className="h-3.5 w-3.5 animate-spin" />
							) : (
								<Play className="h-3 w-3" />
							)}
							Run
						</Button>
					</div>
					<div className="space-y-1.5 text-xs">
						<div className="flex items-center justify-between gap-2 py-1 border-b border-border/50">
							<span className="text-muted-foreground">Schedule</span>
							<span className="font-mono text-foreground truncate">{formData.schedule || '—'}</span>
						</div>
						<div className="flex items-center justify-between gap-2 py-1">
							<span className="text-muted-foreground">Task</span>
							<span className="font-mono text-foreground truncate">{formData.name || 'Unnamed'}</span>
						</div>
					</div>
				</>
			}
		/>
	)
}
