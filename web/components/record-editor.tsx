import { computed, defineComponent, reactive } from 'vue';
import { Info, Save, Trash2, X } from '@lucide/vue';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select';
import { Textarea } from '@/components/ui/textarea';
import type { DnsRecord, ZoneDetail } from '@/lib/api';
import { t } from '@/lib/api';
import p from '@/styles/pages.module.scss';

export const RECORD_TYPES = [
	'A',
	'AAAA',
	'CNAME',
	'TXT',
	'MX',
	'NS',
	'SRV',
	'CAA',
	'PTR',
	'HTTPS',
	'SVCB',
	'TLSA',
	'SSHFP',
	'NAPTR',
	'DS',
	'URI',
	'CERT',
	'LOC',
	'SMIMEA',
] as const;

export const TTL_PRESETS = [
	{ label: () => t('自动 (Auto)', 'Auto'), value: 1 },
	{ label: () => t('1 分钟', '1 min'), value: 60 },
	{ label: () => t('2 分钟', '2 min'), value: 120 },
	{ label: () => t('5 分钟', '5 min'), value: 300 },
	{ label: () => t('10 分钟', '10 min'), value: 600 },
	{ label: () => t('30 分钟', '30 min'), value: 1800 },
	{ label: () => t('1 小时', '1 hr'), value: 3600 },
	{ label: () => t('2 小时', '2 hr'), value: 7200 },
	{ label: () => t('12 小时', '12 hr'), value: 43200 },
	{ label: () => t('1 天', '1 day'), value: 86400 },
];

export interface RecordEditorPayload {
	name: string;
	recordType: string;
	content: string;
	ttl: number;
	priority: number | null;
	dataJson: string;
	comment: string;
	tags: string[];
}

export default defineComponent({
	name: 'RecordEditor',
	props: {
		zone: { type: Object as () => ZoneDetail, required: true },
		record: { type: Object as () => DnsRecord | undefined, default: undefined },
		saving: { type: Boolean, default: false },
	},
	emits: ['save', 'cancel', 'delete'],
	setup(props, { emit }) {
		const form = reactive({
			recordType: props.record?.recordType || 'A',
			name: props.record?.name || '',
			content: props.record?.content || '',
			ttl: props.record ? Number(props.record.ttl) : 1,
			priority: props.record?.priority != null ? Number(props.record.priority) : 10,
			// Structured SRV / CAA / HTTPS / TLSA helpers
			srvWeight: 10,
			srvPort: 443,
			srvTarget: '',
			caaFlags: 0,
			caaTag: 'issue',
			caaValue: 'letsencrypt.org',
			svcbPriority: 1,
			svcbTarget: '.',
			svcbValue: 'alpn="h2,h3"',
			comment: props.record?.comment || '',
			tagsText: props.record?.tags?.join(', ') || '',
			showMeta: Boolean(props.record?.comment || (props.record?.tags && props.record.tags.length > 0)),
		});

		function hydrateStructured() {
			if (!props.record?.dataJson) return;
			try {
				const d = JSON.parse(props.record.dataJson);
				if (form.recordType === 'SRV') {
					form.priority = d.priority ?? 10;
					form.srvWeight = d.weight ?? 10;
					form.srvPort = d.port ?? 443;
					form.srvTarget = d.target ?? '';
				} else if (form.recordType === 'CAA') {
					form.caaFlags = d.flags ?? 0;
					form.caaTag = d.tag ?? 'issue';
					form.caaValue = d.value ?? '';
				} else if (form.recordType === 'HTTPS' || form.recordType === 'SVCB') {
					form.svcbPriority = d.priority ?? 1;
					form.svcbTarget = d.target ?? '.';
					form.svcbValue = d.value ?? '';
				}
			} catch {}
		}
		hydrateStructured();

		const fqdnPreview = computed(() => {
			const n = form.name.trim();
			if (!n || n === '@') return props.zone.name;
			if (n.endsWith(`.${props.zone.name}`) || n === props.zone.name) return n;
			return `${n}.${props.zone.name}`;
		});

		const summarySentence = computed(() => {
			const host = fqdnPreview.value;
			const target =
				form.recordType === 'SRV'
					? `${form.priority} ${form.srvWeight} ${form.srvPort} ${form.srvTarget || '...'}`
					: form.recordType === 'CAA'
						? `${form.caaFlags} ${form.caaTag} "${form.caaValue}"`
						: form.recordType === 'HTTPS' || form.recordType === 'SVCB'
							? `${form.svcbPriority} ${form.svcbTarget} ${form.svcbValue}`
							: form.content.trim() || '...';

			if (form.recordType === 'CNAME' && (form.name.trim() === '' || form.name.trim() === '@')) {
				return props.zone.flattenMode !== 'disabled'
					? t(
							`根域名 ${host} 是 ${target} 的别名，将自动启用 CNAME Flattening 扁平化解析。`,
							`Apex ${host} is an alias of ${target} with automatic CNAME Flattening enabled.`,
						)
					: t(
							`注意：当前域名已关闭 CNAME 扁平化，暂不支持对根域名 @ 添加 CNAME。`,
							`Warning: CNAME Flattening is disabled; root (@) CNAME records are not allowed.`,
						);
			}
			return t(
				`${host}（${form.recordType}）将权威解析到 ${target}。`,
				`${host} (${form.recordType}) resolves to ${target}.`,
			);
		});

		function submit(e: Event) {
			e.preventDefault();
			let content = form.content.trim();
			let dataJson = '';
			let priority: number | null = null;

			if (form.recordType === 'MX') {
				priority = Number(form.priority) || 10;
			} else if (form.recordType === 'SRV') {
				priority = Number(form.priority) || 0;
				content = `${form.srvWeight} ${form.srvPort} ${form.srvTarget.trim()}`;
				dataJson = JSON.stringify({
					priority,
					weight: Number(form.srvWeight) || 0,
					port: Number(form.srvPort) || 0,
					target: form.srvTarget.trim(),
				});
			} else if (form.recordType === 'CAA') {
				content = `${form.caaFlags} ${form.caaTag} "${form.caaValue.trim()}"`;
				dataJson = JSON.stringify({
					flags: Number(form.caaFlags) || 0,
					tag: form.caaTag,
					value: form.caaValue.trim(),
				});
			} else if (form.recordType === 'HTTPS' || form.recordType === 'SVCB') {
				content = `${form.svcbPriority} ${form.svcbTarget.trim()} ${form.svcbValue.trim()}`.trim();
				dataJson = JSON.stringify({
					priority: Number(form.svcbPriority) || 0,
					target: form.svcbTarget.trim() || '.',
					value: form.svcbValue.trim(),
				});
			}

			const tags = form.tagsText
				.split(',')
				.map((x) => x.trim())
				.filter(Boolean);

			const payload: RecordEditorPayload = {
				name: form.name.trim() || '@',
				recordType: form.recordType,
				content,
				ttl: Number(form.ttl) || 1,
				priority,
				dataJson,
				comment: form.comment.trim(),
				tags,
			};
			emit('save', payload);
		}

		return () => (
			<form class={p.editorCard} onSubmit={submit}>
				<div class={p.formGrid}>
					<div class={p.field} style={{ maxWidth: '130px' }}>
						<label>{t('类型 (Type)', 'Type')}</label>
						<NativeSelect
							modelValue={form.recordType}
							onChange={(v: string) => {
								form.recordType = v;
							}}
						>
							{RECORD_TYPES.map((rt) => (
								<NativeSelectOption key={rt} value={rt}>
									{rt}
								</NativeSelectOption>
							))}
						</NativeSelect>
					</div>

					<div class={p.field}>
						<label>{t('名称 (使用 @ 代表根域名)', 'Name (use @ for root)')}</label>
						<Input
							class={p.mono}
							placeholder="www / @ / api"
							modelValue={form.name}
							{...{ 'onUpdate:modelValue': (v: string) => (form.name = v) }}
						/>
					</div>

					{form.recordType === 'SRV' ? (
						<>
							<div class={p.field}>
								<label>{t('优先级 / 权重 / 端口', 'Priority / Weight / Port')}</label>
								<div style={{ display: 'flex', gap: '6px' }}>
									<Input
										type="number"
										modelValue={String(form.priority)}
										{...{ 'onUpdate:modelValue': (v: string) => (form.priority = Number(v)) }}
										placeholder="10"
									/>
									<Input
										type="number"
										modelValue={String(form.srvWeight)}
										{...{ 'onUpdate:modelValue': (v: string) => (form.srvWeight = Number(v)) }}
										placeholder="10"
									/>
									<Input
										type="number"
										modelValue={String(form.srvPort)}
										{...{ 'onUpdate:modelValue': (v: string) => (form.srvPort = Number(v)) }}
										placeholder="443"
									/>
								</div>
							</div>
							<div class={p.field}>
								<label>{t('目标主机 (Target)', 'Target')}</label>
								<Input
									class={p.mono}
									placeholder="sip.example.com"
									modelValue={form.srvTarget}
									{...{ 'onUpdate:modelValue': (v: string) => (form.srvTarget = v) }}
								/>
							</div>
						</>
					) : form.recordType === 'CAA' ? (
						<>
							<div class={p.field} style={{ maxWidth: '150px' }}>
								<label>{t('标签 (Tag)', 'Tag')}</label>
								<NativeSelect
									modelValue={form.caaTag}
									onChange={(v: string) => (form.caaTag = v)}
								>
									<NativeSelectOption value="issue">issue</NativeSelectOption>
									<NativeSelectOption value="issuewild">issuewild</NativeSelectOption>
									<NativeSelectOption value="iodef">iodef</NativeSelectOption>
								</NativeSelect>
							</div>
							<div class={p.field}>
								<label>{t('CA 域名 / 值', 'CA Domain / Value')}</label>
								<Input
									class={p.mono}
									placeholder="letsencrypt.org"
									modelValue={form.caaValue}
									{...{ 'onUpdate:modelValue': (v: string) => (form.caaValue = v) }}
								/>
							</div>
						</>
					) : form.recordType === 'HTTPS' || form.recordType === 'SVCB' ? (
						<>
							<div class={p.field} style={{ maxWidth: '100px' }}>
								<label>{t('优先级', 'Priority')}</label>
								<Input
									type="number"
									modelValue={String(form.svcbPriority)}
									{...{ 'onUpdate:modelValue': (v: string) => (form.svcbPriority = Number(v)) }}
								/>
							</div>
							<div class={p.field}>
								<label>{t('目标 (Target)', 'Target')}</label>
								<Input
									class={p.mono}
									placeholder="."
									modelValue={form.svcbTarget}
									{...{ 'onUpdate:modelValue': (v: string) => (form.svcbTarget = v) }}
								/>
							</div>
							<div class={p.field}>
								<label>SvcParams</label>
								<Input
									class={p.mono}
									placeholder='alpn="h2,h3" ipv4hint="198.51.100.1"'
									modelValue={form.svcbValue}
									{...{ 'onUpdate:modelValue': (v: string) => (form.svcbValue = v) }}
								/>
							</div>
						</>
					) : (
						<>
							{form.recordType === 'MX' && (
								<div class={p.field} style={{ maxWidth: '110px' }}>
									<label>{t('优先级 (Priority)', 'Priority')}</label>
									<Input
										type="number"
										modelValue={String(form.priority)}
										{...{ 'onUpdate:modelValue': (v: string) => (form.priority = Number(v)) }}
									/>
								</div>
							)}
							<div class={p.field} style={{ gridColumn: form.recordType === 'TXT' ? 'span 2' : undefined }}>
								<label>
									{form.recordType === 'A'
										? t('IPv4 地址', 'IPv4 address')
										: form.recordType === 'AAAA'
											? t('IPv6 地址', 'IPv6 address')
											: form.recordType === 'CNAME'
												? t('目标域名 (Target)', 'Target')
												: form.recordType === 'MX'
													? t('邮件服务器 (Mail server)', 'Mail server')
													: t('记录内容 (Content)', 'Content')}
								</label>
								{form.recordType === 'TXT' ? (
									<Textarea
										class={p.codeTextarea}
										style={{ minHeight: '56px' }}
										placeholder="v=spf1 include:_spf.example.com ~all"
										modelValue={form.content}
										{...{ 'onUpdate:modelValue': (v: string) => (form.content = v) }}
									/>
								) : (
									<Input
										class={p.mono}
										placeholder={
											form.recordType === 'A'
												? '203.0.113.10'
												: form.recordType === 'AAAA'
													? '2001:db8::10'
													: 'target.example.com'
										}
										modelValue={form.content}
										{...{ 'onUpdate:modelValue': (v: string) => (form.content = v) }}
									/>
								)}
							</div>
						</>
					)}

					<div class={p.field} style={{ maxWidth: '140px' }}>
						<label>TTL</label>
						<NativeSelect
							modelValue={String(form.ttl)}
							onChange={(v: string) => {
								form.ttl = Number(v);
							}}
						>
							{TTL_PRESETS.map((opt) => (
								<NativeSelectOption key={opt.value} value={String(opt.value)}>
									{opt.label()}
								</NativeSelectOption>
							))}
						</NativeSelect>
					</div>
				</div>

				<div class={p.previewBanner}>
					<Info size={15} />
					<span>{summarySentence.value}</span>
				</div>

				<div>
					<button
						type="button"
						style={{ fontSize: '12px', color: 'var(--cf-accent)', fontWeight: 600 }}
						onClick={() => {
							form.showMeta = !form.showMeta;
						}}
					>
						{form.showMeta
							? t('收起备注与标签', 'Hide comment & tags')
							: t('+ 添加备注与标签 (Comment & Tags)', '+ Add comment & tags')}
					</button>
					{form.showMeta && (
						<div class={p.formGrid} style={{ marginTop: '10px' }}>
							<div class={p.field}>
								<label>{t('备注 (Comment)', 'Comment')}</label>
								<Input
									placeholder={t('例如：生产环境 API 入口', 'e.g. Production API origin')}
									modelValue={form.comment}
									{...{ 'onUpdate:modelValue': (v: string) => (form.comment = v) }}
								/>
							</div>
							<div class={p.field}>
								<label>{t('标签 (逗号分隔)', 'Tags (comma-separated)')}</label>
								<Input
									placeholder="prod, edge, owner:ops"
									modelValue={form.tagsText}
									{...{ 'onUpdate:modelValue': (v: string) => (form.tagsText = v) }}
								/>
							</div>
						</div>
					)}
				</div>

				<div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: '10px' }}>
					<div>
						{props.record && (
							<Button
								type="button"
								variant="outline"
								size="sm"
								onClick={() => emit('delete', props.record)}
								disabled={props.saving}
							>
								<Trash2 size={14} />
								{t('删除记录', 'Delete')}
							</Button>
						)}
					</div>
					<div style={{ display: 'flex', gap: '8px' }}>
						<Button type="button" variant="outline" size="sm" onClick={() => emit('cancel')} disabled={props.saving}>
							<X size={14} />
							{t('取消', 'Cancel')}
						</Button>
						<Button type="submit" size="sm" disabled={props.saving}>
							<Save size={14} />
							{props.saving ? t('正在保存…', 'Saving…') : t('保存', 'Save')}
						</Button>
					</div>
				</div>
			</form>
		);
	},
});
