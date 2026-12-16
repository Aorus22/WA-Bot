import { useState, useEffect } from 'react'
import { Play, Loader2, Eye, EyeOff, Copy, Check } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { Switch } from '@/components/ui/switch'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { api, type Webhook } from '@/lib/api'
import { toast } from 'sonner'
import { useNavigate, useLocation } from 'react-router-dom'
import {
	ScriptEditorWorkspace,
	formatTimeAgo,
	formatTimestamp,
	type ConsoleLogEntry,
} from '@/components/ScriptEditorWorkspace'

export function WebhookEditorPage() {
	const navigate = useNavigate()
	const location = useLocation()
	const webhookFromNav = (location.state as any)?.webhook as Webhook | undefined

	const handleBack = () => {
		if (window.history.length > 1) {
			navigate(-1)
		} else {
			navigate('/webhooks')
		}
	}

	const [formData, setFormData] = useState<Partial<Webhook>>({
		name: '',
		path: '',
		script: `-- Webhook Handler\n-- Available: req.method, req.path, req.body, req.raw_body, req.headers, req.query_params\nlocal nama = req.body and req.body.nama or "unknown"\nsend_text("628123456789@s.whatsapp.net", "Webhook triggered by: " .. nama)\n\nresponse = { status = 200, body = "ok" }`,
		secret: '',
		is_active: true,
	})
	const [isSaving, setIsSaving] = useState(false)
	const [isTesting, setIsTesting] = useState(false)
	const [showSecret, setShowSecret] = useState(false)
	const [copiedPath, setCopiedPath] = useState(false)
	const [testMethod, setTestMethod] = useState('POST')
	const [testBody, setTestBody] = useState('{"nama": "Budi"}')
	const [consoleLogs, setConsoleLogs] = useState<ConsoleLogEntry[]>([
		{ time: formatTimestamp(new Date()), type: 'info', message: 'Ready. Configure request and click Run.' },
	])

	useEffect(() => {
		if (webhookFromNav) setFormData(webhookFromNav)
	}, [webhookFromNav])

	const handleCopyEndpoint = () => {
		const endpoint = `${window.location.origin}/webhook/${formData.path || ''}`
		navigator.clipboard?.writeText(endpoint)
		setCopiedPath(true)
		toast.success('Webhook URL copied')
		setTimeout(() => setCopiedPath(false), 1600)
	}

	const handleSave = async () => {
		if (!formData.name || !formData.path || !formData.script) {
			toast.error('Please fill in all required fields')
			return
		}
		try {
			setIsSaving(true)
			if (formData.id) {
				await api.updateWebhook(formData.id, formData as Webhook)
				toast.success('Webhook updated successfully')
			} else {
				await api.createWebhook(formData as Webhook)
				toast.success('Webhook created successfully')
			}
			handleBack()
		} catch {
			toast.error('Failed to save webhook')
		} finally {
			setIsSaving(false)
		}
	}

	const handleTest = async () => {
		try {
			try {
				JSON.parse(testBody)
			} catch {
				setConsoleLogs((prev) => [
					...prev,
					{
						time: formatTimestamp(new Date()),
						type: 'error',
						message: 'Invalid JSON payload. Please check syntax.',
					},
				])
				toast.error('Invalid JSON payload')
				return
			}
			if (!formData.path || !formData.script) {
				toast.error('Webhook path and script are required')
				return
			}
			setIsTesting(true)
			setConsoleLogs((prev) => [
				...prev,
				{
					time: formatTimestamp(new Date()),
					type: 'invoke',
					message: `Running ${testMethod} /webhook/${formData.path}`,
				},
			])

			const result = await api.testWebhook({
				path: formData.path || 'test',
				script: formData.script || '',
				method: testMethod,
				body: testBody,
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
			} else {
				setConsoleLogs((prev) => [
					...prev,
					{
						time: formatTimestamp(new Date()),
						type: 'success',
						message: 'Execution finished successfully.',
					},
				])
				if (result.response) {
					setConsoleLogs((prev) => [
						...prev,
						{
							time: formatTimestamp(new Date()),
							type: 'print',
							message: `Response: ${JSON.stringify(result.response, null, 2)}`,
						},
					])
				}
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
			title={formData.name || 'Untitled Webhook'}
			sectionLabel="Webhooks"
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
			fileName="webhook.lua"
			aiContextLabel="webhook script"
			configContent={
				<>
					<div className="flex items-center justify-between pb-3 border-b border-border/60">
						<Label htmlFor="webhook-active" className="text-xs font-medium text-foreground">
							Enabled
						</Label>
						<Switch
							id="webhook-active"
							checked={formData.is_active ?? true}
							onCheckedChange={(checked) => setFormData((prev) => ({ ...prev, is_active: checked }))}
						/>
					</div>

					<div className="space-y-1.5">
						<Label className="text-xs font-medium text-muted-foreground">Name</Label>
						<Input
							placeholder="e.g., Order Notification"
							value={formData.name || ''}
							onChange={(e) => setFormData((prev) => ({ ...prev, name: e.target.value }))}
							className="h-8 rounded-md text-xs"
						/>
					</div>

					<div className="space-y-1.5">
						<div className="flex items-center justify-between">
							<Label className="text-xs font-medium text-muted-foreground">Endpoint Path</Label>
							{formData.path && (
								<button
									type="button"
									onClick={handleCopyEndpoint}
									className="inline-flex items-center gap-1 text-[11px] text-muted-foreground hover:text-foreground transition-colors"
									title="Copy webhook URL"
								>
									{copiedPath ? (
										<Check className="h-3 w-3 text-emerald-500" />
									) : (
										<Copy className="h-3 w-3" />
									)}
									<span>{copiedPath ? 'Copied' : 'Copy'}</span>
								</button>
							)}
						</div>
						<div className="relative">
							<span className="absolute left-2.5 top-1/2 -translate-y-1/2 text-[11px] text-muted-foreground font-mono">
								/webhook/
							</span>
							<Input
								placeholder="my-endpoint"
								value={formData.path || ''}
								onChange={(e) =>
									setFormData((prev) => ({
										...prev,
										path: e.target.value.replace(/[^a-zA-Z0-9._-]/g, ''),
									}))
								}
								className="h-8 rounded-md text-xs font-mono pl-[4.75rem]"
							/>
						</div>
					</div>

					<div className="space-y-1.5">
						<Label className="text-xs font-medium text-muted-foreground">Secret</Label>
						<div className="relative">
							<Input
								placeholder="Optional"
								type={showSecret ? 'text' : 'password'}
								value={formData.secret || ''}
								onChange={(e) => setFormData((prev) => ({ ...prev, secret: e.target.value }))}
								className="h-8 rounded-md text-xs font-mono pr-8"
							/>
							<Button
								type="button"
								variant="ghost"
								size="icon"
								className="absolute right-0.5 top-1/2 -translate-y-1/2 h-7 w-7 rounded-md text-muted-foreground hover:text-foreground"
								onClick={() => setShowSecret((s) => !s)}
							>
								{showSecret ? <EyeOff className="h-3.5 w-3.5" /> : <Eye className="h-3.5 w-3.5" />}
							</Button>
						</div>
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
					<div className="flex items-center justify-between gap-2">
						<div className="flex items-center gap-2">
							<Select value={testMethod} onValueChange={setTestMethod}>
								<SelectTrigger className="h-7 px-2 py-0 text-xs font-mono w-[78px] bg-background border-border/80 rounded-md shadow-none">
									<SelectValue />
								</SelectTrigger>
								<SelectContent>
									<SelectItem value="GET">GET</SelectItem>
									<SelectItem value="POST">POST</SelectItem>
									<SelectItem value="PUT">PUT</SelectItem>
									<SelectItem value="DELETE">DELETE</SelectItem>
								</SelectContent>
							</Select>
							<span className="text-xs font-medium text-muted-foreground">Body</span>
						</div>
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
						value={testBody}
						onChange={(e) => setTestBody(e.target.value)}
						spellCheck={false}
						placeholder='{"key": "value"}'
					/>
				</>
			}
		/>
	)
}
