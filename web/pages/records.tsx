import { computed, defineComponent, onMounted, ref, watch } from 'vue';
import { RouterLink, useRoute } from 'vue-router';
import {
	AlertTriangle,
	Download,
	Edit3,
	Plus,
	Radio,
	RefreshCw,
	Search,
	Settings,
	Trash2,
	Upload,
} from '@lucide/vue';
import BindImportDialog from '@/components/bind-import-dialog';
import LookupDrawer from '@/components/lookup-drawer';
import RecordEditor, { RECORD_TYPES, type RecordEditorPayload } from '@/components/record-editor';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Input } from '@/components/ui/input';
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select';
import {
	activeZone,
	client,
	errorMessage,
	loadZoneDetail,
	notify,
	refreshOverview,
	SELECT,
	t,
	type DnsRecord,
} from '@/lib/api';
import p from '@/styles/pages.module.scss';

function formatTTL(ttl: bigint | number): string {
	const v = Number(ttl);
	if (v <= 1) return t('自动 (Auto)', 'Auto');
	if (v < 60) return `${v}s`;
	if (v < 3600) return `${Math.round(v / 60)} min`;
	if (v < 86400) return `${Math.round(v / 3600)} hr`;
	return `${Math.round(v / 86400)} day`;
}

export default defineComponent({
	name: 'RecordsPage',
	setup() {
		const route = useRoute();
		const zoneId = computed(() => String(route.params.id || ''));

		const records = ref<DnsRecord[]>([]);
		const total = ref(0);
		const page = ref(1);
		const pageSize = 50;
		const loading = ref(false);
		const saving = ref(false);
		const syncing = ref(false);

		const search = ref('');
		const recordType = ref('');
		const tagFilter = ref('');

		const adding = ref(false);
		const editingId = ref('');
		const selectedIds = ref<string[]>([]);
		const showImport = ref(false);
		const lookupTarget = ref<{ fqdn: string; recordType: string } | null>(null);

		async function fetchRecords() {
			if (!zoneId.value) return;
			loading.value = true;
			try {
				const res = await client.listRecords({
					input: {
						zoneId: zoneId.value,
						search: search.value.trim() || null,
						recordType: recordType.value || null,
						tag: tagFilter.value.trim() || null,
						page: BigInt(page.value),
						pageSize: BigInt(pageSize),
					},
					$select: SELECT.recordList,
				});
				records.value = (res.items ?? []) as unknown as DnsRecord[];
				total.value = Number(res.total);
				selectedIds.value = selectedIds.value.filter((id) =>
					records.value.some((r) => r.id === id),
				);
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				loading.value = false;
			}
		}

		async function refreshAll() {
			if (!zoneId.value) return;
			await Promise.all([loadZoneDetail(zoneId.value), fetchRecords(), refreshOverview()]);
		}

		onMounted(() => void refreshAll());

		watch(zoneId, () => {
			page.value = 1;
			adding.value = false;
			editingId.value = '';
			selectedIds.value = [];
			void refreshAll();
		});

		let filterTimer: ReturnType<typeof setTimeout>;
		watch([search, recordType, tagFilter], () => {
			page.value = 1;
			clearTimeout(filterTimer);
			filterTimer = setTimeout(() => void fetchRecords(), 160);
		});

		async function saveNew(payload: RecordEditorPayload) {
			saving.value = true;
			try {
				await client.createRecord({
					input: {
						zoneId: zoneId.value,
						name: payload.name,
						recordType: payload.recordType,
						content: payload.content,
						ttl: BigInt(payload.ttl),
						priority: payload.priority != null ? BigInt(payload.priority) : null,
						dataJson: payload.dataJson || null,
						comment: payload.comment || null,
						tags: payload.tags.length > 0 ? payload.tags : null,
						disabled: false,
					},
					$select: SELECT.record,
				});
				adding.value = false;
				notify(t(`记录 ${payload.name} (${payload.recordType}) 已保存并发布`, `Saved ${payload.name} (${payload.recordType})`));
				await refreshAll();
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				saving.value = false;
			}
		}

		async function saveEdit(rec: DnsRecord, payload: RecordEditorPayload) {
			saving.value = true;
			try {
				await client.updateRecord({
					id: rec.id,
					input: {
						zoneId: zoneId.value,
						name: payload.name,
						recordType: payload.recordType,
						content: payload.content,
						ttl: BigInt(payload.ttl),
						priority: payload.priority != null ? BigInt(payload.priority) : null,
						dataJson: payload.dataJson || null,
						comment: payload.comment || null,
						tags: payload.tags.length > 0 ? payload.tags : null,
						disabled: rec.disabled,
					},
					$select: SELECT.record,
				});
				editingId.value = '';
				notify(t(`已更新 ${payload.name} (${payload.recordType})`, `Updated ${payload.name} (${payload.recordType})`));
				await refreshAll();
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				saving.value = false;
			}
		}

		async function removeRecord(rec: DnsRecord) {
			if (!window.confirm(t(`删除记录 ${rec.fqdn} (${rec.recordType})？`, `Delete ${rec.fqdn} (${rec.recordType})?`))) {
				return;
			}
			saving.value = true;
			try {
				await client.deleteRecord({ zoneId: zoneId.value, id: rec.id });
				editingId.value = '';
				notify(t(`已删除 ${rec.fqdn} (${rec.recordType})`, `Deleted ${rec.fqdn} (${rec.recordType})`));
				await refreshAll();
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				saving.value = false;
			}
		}

		async function runBatch(action: 'delete' | 'set_ttl', opts?: { ttl?: number }) {
			if (selectedIds.value.length === 0) return;
			if (
				action === 'delete' &&
				!window.confirm(
					t(`确定批量删除选中的 ${selectedIds.value.length} 条记录？`, `Delete ${selectedIds.value.length} selected records?`),
				)
			) {
				return;
			}
			saving.value = true;
			try {
				const res = await client.batchRecords({
					input: {
						zoneId: zoneId.value,
						action,
						recordIds: [...selectedIds.value],
						ttl: opts?.ttl != null ? BigInt(opts.ttl) : null,
					},
					$select: SELECT.batchResult,
				});
				selectedIds.value = [];
				notify(
					t(
						`批量操作完成，共影响 ${String(res.affected)} 条记录 (Serial ${String(res.serial)})`,
						`Batch complete: ${String(res.affected)} affected (Serial ${String(res.serial)})`,
					),
				);
				await refreshAll();
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				saving.value = false;
			}
		}

		async function forceSync() {
			syncing.value = true;
			try {
				const rep = await client.syncZone({
					id: zoneId.value,
					force: true,
					$select: SELECT.syncReport,
				});
				const st =
					rep.syncStatus === 'synced'
						? t('已同步', 'Synced')
						: rep.syncStatus === 'failed'
							? t('同步失败', 'Failed')
							: t('同步中', 'Syncing');
				notify(
					t(
						`同步状态：${st} · 版本 ${String(rep.serial)}`,
						`Sync: ${st} · Serial ${String(rep.serial)}`,
					),
					rep.syncStatus === 'failed',
				);
				await refreshAll();
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				syncing.value = false;
			}
		}

		function toggleSelectAll(checked: boolean) {
			selectedIds.value = checked ? records.value.map((r) => r.id) : [];
		}

		function toggleSelectOne(id: string, checked: boolean) {
			if (checked) {
				if (!selectedIds.value.includes(id)) selectedIds.value = [...selectedIds.value, id];
			} else {
				selectedIds.value = selectedIds.value.filter((x) => x !== id);
			}
		}

		const headerSelectState = computed<boolean | 'indeterminate'>(() => {
			if (records.value.length === 0 || selectedIds.value.length === 0) return false;
			return selectedIds.value.length === records.value.length ? true : 'indeterminate';
		});

		return () => {
			const zone = activeZone.value;
			if (!zone) {
				return <div class={p.emptyState}>{t('正在加载域名信息…', 'Loading zone…')}</div>;
			}
			const totalPages = Math.max(1, Math.ceil(total.value / pageSize));

			return (
				<div class={p.page}>
					<div class={p.pageHeader}>
						<div>
							<h1>{t(`DNS 记录 · ${zone.name}`, `DNS Records · ${zone.name}`)}</h1>
							<p class={p.subtitle}>
								{t(
									`共 ${total.value} 条记录 · 版本 ${String(zone.serial)} · 名称服务器: ${zone.nameservers.join(', ') || zone.primaryNs}`,
									`${total.value} records · Serial ${String(zone.serial)} · NS: ${zone.nameservers.join(', ') || zone.primaryNs}`,
								)}
							</p>
						</div>
						<div class={p.headerActions}>
							<Button variant="outline" size="sm" onClick={() => (showImport.value = true)}>
								<Upload size={14} />
								{t('导入 BIND', 'Import BIND')}
							</Button>
							<a href={`/api/zones/${zone.id}/export`} download={`${zone.name}.zone`}>
								<Button variant="outline" size="sm">
									<Download size={14} />
									{t('导出 BIND', 'Export BIND')}
								</Button>
							</a>
							<Button variant="outline" size="sm" loading={syncing.value} onClick={() => void forceSync()}>
								<RefreshCw size={14} />
								{t('立即同步', 'Sync Now')}
							</Button>
							<RouterLink to={{ name: 'settings', params: { id: zone.id } }}>
								<Button variant="outline" size="sm">
									<Settings size={14} />
									{t('设置', 'Settings')}
								</Button>
							</RouterLink>
							<Button
								size="sm"
								onClick={() => {
									editingId.value = '';
									adding.value = !adding.value;
								}}
							>
								<Plus size={14} />
								{t('添加记录', 'Add record')}
							</Button>
						</div>
					</div>

					{zone.paused && (
						<div class={p.previewBanner} style={{ borderColor: 'var(--cf-orange)', background: 'var(--cf-orange-soft)' }}>
							<AlertTriangle size={16} style={{ color: 'var(--cf-orange)' }} />
							<span>
								{t(
									'当前域名已暂停解析更新，修改将仅暂存，恢复后会自动下发并生效。',
									'Syncing is paused for this domain. Edits are saved as drafts until resumed.',
								)}
							</span>
						</div>
					)}

					<div class={p.panel}>
						<div class={p.toolbar}>
							<div class={p.searchWrap}>
								<Search size={15} />
								<Input
									class={p.searchInput}
									placeholder={t('搜索记录名、IP、目标内容、备注…', 'Search DNS records by name, content, comment…')}
									modelValue={search.value}
									{...{ 'onUpdate:modelValue': (v: string) => (search.value = v) }}
								/>
							</div>

							<NativeSelect
								aria-label={t('按类型筛选', 'Filter by type')}
								modelValue={recordType.value}
								onChange={(v: string) => (recordType.value = v)}
							>
								<NativeSelectOption value="">{t('全部类型', 'All Types')}</NativeSelectOption>
								{RECORD_TYPES.map((rt) => (
									<NativeSelectOption key={rt} value={rt}>
										{rt}
									</NativeSelectOption>
								))}
							</NativeSelect>

							<div style={{ width: '150px' }}>
								<Input
									placeholder={t('按标签筛选…', 'Filter tag…')}
									modelValue={tagFilter.value}
									{...{ 'onUpdate:modelValue': (v: string) => (tagFilter.value = v) }}
								/>
							</div>
						</div>

						{selectedIds.value.length > 0 && (
							<div class={p.batchBar}>
								<strong>
									{t(`已选择 ${selectedIds.value.length} 条记录`, `${selectedIds.value.length} selected`)}
								</strong>
								<div style={{ display: 'flex', gap: '6px', flexWrap: 'wrap' }}>
									<Button
										variant="outline"
										size="xs"
										disabled={saving.value}
										onClick={() => void runBatch('set_ttl', { ttl: 1 })}
									>
										{t('TTL 设为自动', 'Set Auto TTL')}
									</Button>
									<Button
										variant="destructive"
										size="xs"
										disabled={saving.value}
										onClick={() => void runBatch('delete')}
									>
										<Trash2 size={13} />
										{t('批量删除', 'Delete Selected')}
									</Button>
								</div>
							</div>
						)}

						{adding.value && (
							<RecordEditor
								zone={zone}
								saving={saving.value}
								onSave={(payload: RecordEditorPayload) => void saveNew(payload)}
								onCancel={() => (adding.value = false)}
							/>
						)}

						<div class={p.tableWrap}>
							<table class={p.table}>
								<thead>
									<tr>
										<th style={{ width: '36px' }}>
											<Checkbox
												aria-label={t('全选', 'Select all')}
												modelValue={headerSelectState.value}
												onChange={(checked: boolean) => toggleSelectAll(checked)}
											/>
										</th>
										<th style={{ width: '86px' }}>{t('类型', 'Type')}</th>
										<th>{t('名称', 'Name')}</th>
										<th>{t('内容', 'Content')}</th>
										<th style={{ width: '105px' }}>TTL</th>
										<th style={{ width: '126px', textAlign: 'right' }}>{t('操作', 'Actions')}</th>
									</tr>
								</thead>
								<tbody>
									{records.value.length === 0 ? (
										<tr>
											<td colspan={6}>
												<div class={p.emptyState}>
													<h3>{loading.value ? t('加载中…', 'Loading…') : t('暂无匹配记录', 'No DNS records found')}</h3>
													{!loading.value && (
														<Button size="sm" onClick={() => (adding.value = true)}>
															<Plus size={14} />
															{t('添加首条 DNS 记录', 'Add your first record')}
														</Button>
													)}
												</div>
											</td>
										</tr>
									) : (
										records.value.map((rec) => {
											const isEditing = editingId.value === rec.id;
											return (
												<>
													<tr key={rec.id}>
														<td>
															<Checkbox
																modelValue={selectedIds.value.includes(rec.id)}
																onChange={(checked: boolean) => toggleSelectOne(rec.id, checked)}
															/>
														</td>
														<td>
															<span class={p.typeBadge}>{rec.recordType}</span>
														</td>
														<td>
															<div class={p.mono} style={{ fontWeight: 600 }}>
																{rec.name}
															</div>
															{(rec.comment || rec.tags.length > 0) && (
																<div style={{ marginTop: '3px', display: 'flex', flexWrap: 'wrap', gap: '4px', alignItems: 'center' }}>
																	{rec.tags.map((tag) => (
																		<span key={tag} class={p.tag}>
																			{tag}
																		</span>
																	))}
																	{rec.comment && (
																		<span style={{ fontSize: '11.5px', color: 'var(--cf-muted)' }}>
																			{rec.comment}
																		</span>
																	)}
																</div>
															)}
														</td>
														<td>
															<div class={p.mono} style={{ wordBreak: 'break-all' }}>
																{rec.priority != null && rec.recordType === 'MX'
																	? `${String(rec.priority)} ${rec.content}`
																	: rec.content}
															</div>
															{rec.effectiveTarget && rec.effectiveTarget !== rec.content && (
																<div style={{ fontSize: '11.5px', color: 'var(--cf-accent)', marginTop: '2px' }}>
																	{t('扁平化返回', 'Flattened ->')}{' '}
																	<span class={p.mono}>{rec.effectiveTarget}</span>
																</div>
															)}
														</td>
														<td style={{ whiteSpace: 'nowrap' }}>{formatTTL(rec.ttl)}</td>
														<td>
															<div class={p.inlineActions}>
																<button
																	class={p.iconBtn}
																	title={t('解析测试', 'Test lookup')}
																	onClick={() => {
																		lookupTarget.value = {
																			fqdn: rec.fqdn,
																			recordType:
																				rec.recordType === 'CNAME' && rec.flattenedIps.length > 0
																					? 'A'
																					: rec.recordType,
																		};
																	}}
																>
																	<Radio size={15} />
																</button>
																<button
																	class={p.iconBtn}
																	title={t('编辑记录', 'Edit record')}
																	onClick={() => {
																		adding.value = false;
																		editingId.value = isEditing ? '' : rec.id;
																	}}
																>
																	<Edit3 size={15} />
																</button>
																<button
																	class={[p.iconBtn, p.dangerBtn]}
																	title={t('删除记录', 'Delete record')}
																	disabled={saving.value}
																	onClick={() => void removeRecord(rec)}
																>
																	<Trash2 size={15} />
																</button>
															</div>
														</td>
													</tr>
													{isEditing && (
														<tr key={`${rec.id}-editor`}>
															<td colspan={6} style={{ padding: 0 }}>
																<RecordEditor
																	zone={zone}
																	record={rec}
																	saving={saving.value}
																	onSave={(payload: RecordEditorPayload) => void saveEdit(rec, payload)}
																	onDelete={(r: DnsRecord) => void removeRecord(r)}
																	onCancel={() => (editingId.value = '')}
																/>
															</td>
														</tr>
													)}
												</>
											);
										})
									)}
								</tbody>
							</table>
						</div>

						{totalPages > 1 && (
							<div class={p.panelHeader}>
								<span style={{ fontSize: '12.5px', color: 'var(--cf-muted)' }}>
									{t(`第 ${page.value} / ${totalPages} 页 · 共 ${total.value} 条`, `Page ${page.value} of ${totalPages} · ${total.value} records`)}
								</span>
								<div style={{ display: 'flex', gap: '6px' }}>
									<Button
										variant="outline"
										size="xs"
										disabled={page.value <= 1}
										onClick={() => {
											page.value -= 1;
											void fetchRecords();
										}}
									>
										{t('上一页', 'Prev')}
									</Button>
									<Button
										variant="outline"
										size="xs"
										disabled={page.value >= totalPages}
										onClick={() => {
											page.value += 1;
											void fetchRecords();
										}}
									>
										{t('下一页', 'Next')}
									</Button>
								</div>
							</div>
						)}
					</div>

					{showImport.value && (
						<BindImportDialog
							zoneId={zone.id}
							zoneName={zone.name}
							onClose={() => (showImport.value = false)}
							onImported={() => void refreshAll()}
						/>
					)}

					{lookupTarget.value && (
						<LookupDrawer
							zoneId={zone.id}
							initialFqdn={lookupTarget.value.fqdn}
							initialType={lookupTarget.value.recordType}
							onClose={() => (lookupTarget.value = null)}
						/>
					)}
				</div>
			);
		};
	},
});
