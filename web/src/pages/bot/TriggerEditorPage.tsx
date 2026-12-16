import { useState, useEffect } from 'react'
import { Play, Loader2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { Switch } from '@/components/ui/switch'
import { api, type Trigger } from '@/lib/api'
import { toast } from 'sonner'
import { useNavigate, useLocation } from 'react-router-dom'
import {
	ScriptEditorWorkspace,
	formatTimeAgo,
	formatTimestamp,
	type ConsoleLogEntry,
} from '@/components/ScriptEditorWorkspace'

function parseJsonMessage(jsonStr: string): { message: string; error?: string } {
	try {
		const payload = JSON.parse(jsonStr)
		const body = payload?.message?.body ?? payload?.body ?? payload?.message ?? ''
		return { message: String(body) }
	} catch {
		return { message: '', error: 'Invalid JSON' }
	}
}

const DEFAULT_PAYLOAD = JSON.stringify(
	{
		event: 'message.received',
		message: {
			from: '6281234567890',
			body: 'hello',
			timestamp: Math.floor(Date.now() / 1000),
		},
	},
	null,
	2
)

export function TriggerEditorPage() {
	const navigate = useNavigate()
	const location = useLocation()
	const triggerFromNav = (location.state as any)?.trigger as Trigger | undefined

	const handleBack = () => {
		if (window.history.length > 1) {
			navigate(-1)
		} else {
			navigate('/triggers')
		}
	}

	const [formData, setFormData] = useState<Partial<Trigger>>({
		name: '',
		pattern: '',
		script: `-- Available: sender, content, matches, send_text(), fetch()...\nlocal param = matches[1]\nprint("Simulating response for: " .. (param or "none"))\nsend_text(sender, "You said: " .. (param or "nothing"))`,
		priority: 0,
		is_active: true,
	})
	const [isSaving, setIsSaving] = useState(false)
	const [isTesting, setIsTesting] = useState(false)
	const [jsonPayload, setJsonPayload] = useState(DEFAULT_PAYLOAD)
	const [consoleLogs, setConsoleLogs] = useState<ConsoleLogEntry[]>([
		{ time: formatTimestamp(new Date()), type: 'info', message: 'Ready. Configure a payload and click Run.' },
	])

	useEffect(() => {
		if (triggerFromNav) {
			setFormData(triggerFromNav)
		}
	}, [triggerFromNav])

	const handleSave = async () => {
		if (!formData.name || !formData.pattern || !formData.script) {
			toast.error('Please fill in all required fields')
			return
		}
		try {
			setIsSaving(true)
			if (formData.id) {
				await api.updateTrigger(formData.id, formData as Trigger)
				toast.success('Trigger updated successfully')
			} else {
				await api.createTrigger(formData as Trigger)
				toast.success('Trigger created successfully')
			}
			handleBack()
		} catch {
			toast.error('Failed to save trigger')
		} finally {
			setIsSaving(false)
		}
	}

	const handleTest = async () => {
		const { message, error: parseError } = parseJsonMessage(jsonPayload)
		if (parseError) {
			setConsoleLogs((prev) => [
				...prev,
				{
					time: formatTimestamp(new Date()),
					type: 'error',
					message: 'Failed to parse JSON payload. Please check syntax.',
				},
			])
			toast.error('Invalid JSON payload')
			return
		}
		if (!formData.pattern || !formData.script || !message) {
			toast.error('Pattern, script, and test message are required')
			return
		}
		try {
			setIsTesting(true)
			setConsoleLogs((prev) => [
				...prev,
				{
					time: formatTimestamp(new Date()),
					type: 'invoke',
					message: `Running pattern: ${formData.pattern}`,
				},
			])

			const result = await api.testTrigger({
				pattern: formData.pattern,
				script: formData.script,
				message,
			})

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
			}

			if (result.matched) {
				setConsoleLogs((prev) => [
					...prev,
					{
						time: formatTimestamp(new Date()),
						type: 'success',
						message: 'Matched. Execution finished.',
					},
				])
				if (result.matches?.length > 0) {
					setConsoleLogs((prev) => [
						...prev,
						{
							time: formatTimestamp(new Date()),
							type: 'info',
							message: `Matches: [${result.matches.join(', ')}]`,
						},
					])
				}
			} else {
				setConsoleLogs((prev) => [
					...prev,
					{
						time: formatTimestamp(new Date()),
						type: 'error',
						message: 'No match — pattern did not match the message.',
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
			title={formData.name || 'Untitled Trigger'}
			sectionLabel="Triggers"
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
			fileName="trigger.lua"
			aiContextLabel="trigger script"
			configContent={
				<>
					<div className="flex items-center justify-between pb-3 border-b border-border/60">
						<Label htmlFor="trigger-active" className="text-xs font-medium text-foreground">
							Enabled
						</Label>
						<Switch
							id="trigger-active"
							checked={formData.is_active ?? true}
							onCheckedChange={(checked) => setFormData((prev) => ({ ...prev, is_active: checked }))}
						/>
					</div>

					<div className="space-y-1.5">
						<Label className="text-xs font-medium text-muted-foreground">Name</Label>
						<Input
							placeholder="e.g., Auto Reply Greeting"
							value={formData.name || ''}
							onChange={(e) => setFormData((prev) => ({ ...prev, name: e.target.value }))}
							className="h-8 rounded-md text-xs"
						/>
					</div>

					<div className="space-y-1.5">
						<Label className="text-xs font-medium text-muted-foreground">Regex Pattern</Label>
						<Input
							placeholder="^!test\s+(.*)"
							value={formData.pattern || ''}
							onChange={(e) => setFormData((prev) => ({ ...prev, pattern: e.target.value }))}
							className="h-8 rounded-md text-xs font-mono"
						/>
					</div>

					<div className="space-y-1.5">
						<Label className="text-xs font-medium text-muted-foreground">Priority</Label>
						<Input
							type="number"
							placeholder="0"
							value={formData.priority ?? 0}
							onChange={(e) =>
								setFormData((prev) => ({ ...prev, priority: parseInt(e.target.value, 10) || 0 }))
							}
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
						<span className="text-xs font-medium text-muted-foreground">Payload (JSON)</span>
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
					<textarea
						className="w-full h-36 rounded-md border border-border/80 bg-[#181818] text-zinc-200 font-mono text-xs p-2.5 resize-none outline-none focus:border-ring custom-scrollbar"
						value={jsonPayload}
						onChange={(e) => setJsonPayload(e.target.value)}
						spellCheck={false}
					/>
				</>
			}
		/>
	)
}
