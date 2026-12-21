import { defineComponent, ref } from 'vue';
import { FileUp, Upload, X } from '@lucide/vue';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Textarea } from '@/components/ui/textarea';
import { client, errorMessage, notify, SELECT, t, type BindImportPreview } from '@/lib/api';
import p from '@/styles/pages.module.scss';

export default defineComponent({
	name: 'BindImportDialog',
	props: {
		zoneId: { type: String, required: true },
		zoneName: { type: String, required: true },
	},
	emits: ['close', 'imported'],
	setup(props, { emit }) {
		const content = ref('');
		const overwrite = ref(false);
		const busy = ref(false);
		const preview = ref<BindImportPreview>();

		async function onFileChange(e: Event) {
			const file = (e.target as HTMLInputElement).files?.[0];
			if (!file) return;
			content.value = await file.text();
			preview.value = undefined;
		}

		async function runPreview() {
			if (!content.value.trim()) return;
			busy.value = true;
			try {
				preview.value = (await client.previewBindImport({
					zoneId: props.zoneId,
					content: content.value,
					$select: SELECT.bindPreview,
				})) as unknown as BindImportPreview;
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				busy.value = false;
			}
		}

		async function applyImport() {
			busy.value = true;
			try {
				const res = await client.applyBindImport({
					zoneId: props.zoneId,
					content: content.value,
					overwrite: overwrite.value,
					$select: SELECT.bindResult,
				});
				notify(
					t(
						`已导入 ${String(res.imported)} 条记录（跳过 ${String(res.skipped)} 条），Serial ${String(res.serial)}`,
						`Imported ${String(res.imported)} records (${String(res.skipped)} skipped), Serial ${String(res.serial)}`,
					),
				);
				emit('imported');
				emit('close');
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				busy.value = false;
			}
		}

		return () => (
			<div class={p.modalBackdrop} onClick={(e) => e.target === e.currentTarget && emit('close')}>
				<div class={p.modalCard}>
					<div class={p.panelHeader}>
						<div>
							<h2>{t(`导入 BIND 文件 · ${props.zoneName}`, `Import BIND File · ${props.zoneName}`)}</h2>
							<p class={p.subtitle}>
								{t('粘贴或上传标准 BIND 记录文件，导入前可先预览新增与跳过项。', 'Paste or upload a standard BIND file and preview changes before importing.')}
							</p>
						</div>
						<button class={p.iconBtn} onClick={() => emit('close')} aria-label="Close">
							<X size={16} />
						</button>
					</div>

					<div class={p.panelBody}>
						<div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: '10px' }}>
							<label style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', cursor: 'pointer', fontSize: '13px', color: 'var(--cf-accent)', fontWeight: 600 }}>
								<FileUp size={15} />
								{t('选择 .zone / .txt 文件', 'Choose .zone / .txt file')}
								<input type="file" accept=".zone,.txt,.db" style={{ display: 'none' }} onChange={onFileChange} />
							</label>
							<div class={p.toggleRow}>
								<Checkbox
									modelValue={overwrite.value}
									onChange={(checked: boolean) => (overwrite.value = checked)}
								/>
								<span
									style={{ fontSize: '12.5px' }}
									onClick={() => (overwrite.value = !overwrite.value)}
								>
									{t('覆盖清空当前区已有记录', 'Replace all existing records')}
								</span>
							</div>
						</div>

						<Textarea
							class={p.codeTextarea}
							style={{ minHeight: '160px' }}
							placeholder={`$TTL 300\nwww\tIN\tA\t203.0.113.10\nmail\tIN\tMX\t10 mail.${props.zoneName}.\n@\tIN\tTXT\t"v=spf1 ~all"`}
							modelValue={content.value}
							{...{
								'onUpdate:modelValue': (v: string) => {
									content.value = v;
									preview.value = undefined;
								},
							}}
						/>

						{preview.value && (
							<div class={p.panel}>
								<div class={p.panelHeader}>
									<strong>
										{t(
											`解析 ${String(preview.value.totalParsed)} 条：将新增 ${String(preview.value.toAdd)} 条，跳过 ${String(preview.value.toSkip)} 条`,
											`Parsed ${String(preview.value.totalParsed)}: +${String(preview.value.toAdd)} add, ${String(preview.value.toSkip)} skip`,
										)}
									</strong>
								</div>
								<div class={p.tableWrap} style={{ maxHeight: '210px' }}>
									<table class={p.table}>
										<thead>
											<tr>
												<th>{t('状态', 'Status')}</th>
												<th>{t('类型', 'Type')}</th>
												<th>{t('名称', 'Name')}</th>
												<th>{t('内容', 'Content')}</th>
											</tr>
										</thead>
										<tbody>
											{preview.value.items.map((it, idx) => (
												<tr key={idx}>
													<td>
														<span class={it.status === 'add' ? p.pillOk : p.pillWarn}>{it.status}</span>
													</td>
													<td>
														<span class={p.typeBadge}>{it.recordType}</span>
													</td>
													<td class={p.mono}>{it.name}</td>
													<td class={p.mono}>{it.content}</td>
												</tr>
											))}
										</tbody>
									</table>
								</div>
							</div>
						)}

						<div style={{ display: 'flex', justifyContent: 'flex-end', gap: '8px' }}>
							<Button variant="outline" size="sm" onClick={() => emit('close')} disabled={busy.value}>
								{t('取消', 'Cancel')}
							</Button>
							<Button variant="outline" size="sm" onClick={runPreview} disabled={busy.value || !content.value.trim()}>
								{t('预解析预览', 'Preview Diff')}
							</Button>
							<Button size="sm" onClick={applyImport} disabled={busy.value || !content.value.trim()}>
								<Upload size={14} />
								{t('确认导入并发布', 'Import & Publish')}
							</Button>
						</div>
					</div>
				</div>
			</div>
		);
	},
});
