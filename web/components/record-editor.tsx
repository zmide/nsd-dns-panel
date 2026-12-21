import { computed, defineComponent, reactive, watch } from 'vue';
import { Info, Save, Trash2, X } from '@lucide/vue';
import { Button } from '@/components/ui/button';
import ProxyToggle from '@/components/proxy-toggle';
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
	proxied: boolean;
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
			proxied: props.record ? props.record.proxied : false,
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

		const proxiable = computed(() => ['A', 'AAAA', 'CNAME'].includes(form.recordType));

		watch(
			() => form.recordType,
			(rt) => {
				if (!['A', 'AAAA', 'CNAME'].includes(rt)) {
					form.proxied = false;
				}
			},
		);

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

			if (form.proxied && proxiable.value) {
				const edge =
					props.zone.proxyIpv4Pool.length > 0
						? props.zone.proxyIpv4Pool.join(', ')
						: props.zone.proxyCnameTarget || t('已配置代理池', 'configured Edge Pool');
				return t(
					`${host} 指向源站 ${target}，且流量将通过小黄云代理（权威返回 ${edge}）。`,
					`${host} points to ${target} and has its traffic proxied via Edge Pool (${edge}).`,
				);
			}
			if (form.recordType === 'CNAME' && (form.name.trim() === '' || form.name.trim() === '@')) {
				return props.zone.flattenMode !== 'disabled'
					? t(
							`根域名 ${host} 是 ${target} 的别名，将自动启用 CNAME Flattening 扁平化为 A/AAAA。`,
							`Apex ${host} is an alias of ${target} with automatic CNAME Flattening enabled.`,
						)
					: t(
							`注意：当前 Zone 已关闭 CNAME Flattening，RFC 1034 不允许根域名 @ 添加 CNAME。`,
							`Warning: CNAME Flattening is disabled; RFC 1034 disallows apex (@) CNAME.`,
						);
			}
			return t(
				`${host}（${form.recordType}）直接解析到 ${target}（仅 DNS）。`,
				`${host} (${form.recordType}) points directly to ${target} (DNS only).`,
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
				proxied: proxiable.value ? form.proxied : false,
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
						<select
							class={p.select}
							value={form.recordType}
							onChange={(e) => {
								form.recordType = (e.target as HTMLSelectElement).value;
							}}
						>
							{RECORD_TYPES.map((rt) => (
								<option key={rt} value={rt}>
									{rt}
								</option>
							))}
						</select>
					</div>

					<div class={p.field}>
						<label>{t('名称 (使用 @ 代表根域名)', 'Name (use @ for root)')}</label>
						<input
							class={[p.input, p.mono]}
							placeholder="www / @ / api"
							value={form.name}
							onInput={(e) => {
								form.name = (e.target as HTMLInputElement).value;
							}}
						/>
					</div>

					{form.recordType === 'SRV' ? (
						<>
							<div class={p.field}>
								<label>{t('优先级 / 权重 / 端口', 'Priority / Weight / Port')}</label>
								<div style={{ display: 'flex', gap: '6px' }}>
									<input
										type="number"
										class={p.input}
										value={form.priority}
										onInput={(e) => (form.priority = Number((e.target as HTMLInputElement).value))}
										placeholder="10"
									/>
									<input
										type="number"
										class={p.input}
										value={form.srvWeight}
										onInput={(e) => (form.srvWeight = Number((e.target as HTMLInputElement).value))}
										placeholder="10"
									/>
									<input
										type="number"
										class={p.input}
										value={form.srvPort}
										onInput={(e) => (form.srvPort = Number((e.target as HTMLInputElement).value))}
										placeholder="443"
									/>
								</div>
							</div>
							<div class={p.field}>
								<label>{t('目标主机 (Target)', 'Target')}</label>
								<input
									class={[p.input, p.mono]}
									placeholder="sip.example.com"
									value={form.srvTarget}
									onInput={(e) => (form.srvTarget = (e.target as HTMLInputElement).value)}
								/>
							</div>
						</>
					) : form.recordType === 'CAA' ? (
						<>
							<div class={p.field} style={{ maxWidth: '150px' }}>
								<label>{t('标签 (Tag)', 'Tag')}</label>
								<select
									class={p.select}
									value={form.caaTag}
									onChange={(e) => (form.caaTag = (e.target as HTMLSelectElement).value)}
								>
									<option value="issue">issue</option>
									<option value="issuewild">issuewild</option>
									<option value="iodef">iodef</option>
								</select>
							</div>
							<div class={p.field}>
								<label>{t('CA 域名 / 值', 'CA Domain / Value')}</label>
								<input
									class={[p.input, p.mono]}
									placeholder="letsencrypt.org"
									value={form.caaValue}
									onInput={(e) => (form.caaValue = (e.target as HTMLInputElement).value)}
								/>
							</div>
						</>
					) : form.recordType === 'HTTPS' || form.recordType === 'SVCB' ? (
						<>
							<div class={p.field} style={{ maxWidth: '100px' }}>
								<label>{t('优先级', 'Priority')}</label>
								<input
									type="number"
									class={p.input}
									value={form.svcbPriority}
									onInput={(e) => (form.svcbPriority = Number((e.target as HTMLInputElement).value))}
								/>
							</div>
							<div class={p.field}>
								<label>{t('目标 (Target)', 'Target')}</label>
								<input
									class={[p.input, p.mono]}
									placeholder="."
									value={form.svcbTarget}
									onInput={(e) => (form.svcbTarget = (e.target as HTMLInputElement).value)}
								/>
							</div>
							<div class={p.field}>
								<label>SvcParams</label>
								<input
									class={[p.input, p.mono]}
									placeholder='alpn="h2,h3" ipv4hint="198.51.100.1"'
									value={form.svcbValue}
									onInput={(e) => (form.svcbValue = (e.target as HTMLInputElement).value)}
								/>
							</div>
						</>
					) : (
						<>
							{form.recordType === 'MX' && (
								<div class={p.field} style={{ maxWidth: '110px' }}>
									<label>{t('优先级 (Priority)', 'Priority')}</label>
									<input
										type="number"
										class={p.input}
										value={form.priority}
										onInput={(e) => (form.priority = Number((e.target as HTMLInputElement).value))}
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
									<textarea
										class={p.textarea}
										style={{ minHeight: '56px' }}
										placeholder="v=spf1 include:_spf.example.com ~all"
										value={form.content}
										onInput={(e) => (form.content = (e.target as HTMLTextAreaElement).value)}
									/>
								) : (
									<input
										class={[p.input, p.mono]}
										placeholder={
											form.recordType === 'A'
												? '203.0.113.10'
												: form.recordType === 'AAAA'
													? '2001:db8::10'
													: 'target.example.com'
										}
										value={form.content}
										onInput={(e) => (form.content = (e.target as HTMLInputElement).value)}
									/>
								)}
							</div>
						</>
					)}

					<div class={p.field} style={{ maxWidth: '150px' }}>
						<label>{t('代理状态', 'Proxy status')}</label>
						<ProxyToggle
							proxied={form.proxied}
							proxiable={proxiable.value}
							onToggle={(v: boolean) => {
								form.proxied = v;
							}}
						/>
					</div>

					<div class={p.field} style={{ maxWidth: '135px' }}>
						<label>TTL</label>
						<select
							class={p.select}
							value={form.ttl}
							disabled={form.proxied && proxiable.value}
							onChange={(e) => {
								form.ttl = Number((e.target as HTMLSelectElement).value);
							}}
						>
							{TTL_PRESETS.map((opt) => (
								<option key={opt.value} value={opt.value}>
									{opt.label()}
								</option>
							))}
						</select>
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
								<input
									class={p.input}
									placeholder={t('例如：生产环境 API 入口', 'e.g. Production API origin')}
									value={form.comment}
									onInput={(e) => (form.comment = (e.target as HTMLInputElement).value)}
								/>
							</div>
							<div class={p.field}>
								<label>{t('标签 (逗号分隔)', 'Tags (comma-separated)')}</label>
								<input
									class={p.input}
									placeholder="prod, edge, owner:ops"
									value={form.tagsText}
									onInput={(e) => (form.tagsText = (e.target as HTMLInputElement).value)}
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
							{props.saving ? t('正在同步 NSD…', 'Syncing NSD…') : t('保存并发布', 'Save')}
						</Button>
					</div>
				</div>
			</form>
		);
	},
});
