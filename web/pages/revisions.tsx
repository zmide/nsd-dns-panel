import { computed, defineComponent, onMounted, ref, watch } from 'vue';
import { useRoute } from 'vue-router';
import { FileClock, History, RefreshCw, RotateCcw } from '@lucide/vue';
import { Button } from '@/components/ui/button';
import {
	activeZone,
	client,
	errorMessage,
	loadZoneDetail,
	notify,
	refreshOverview,
	SELECT,
	t,
	type AuditLogEntry,
	type ZoneRevision,
} from '@/lib/api';
import p from '@/styles/pages.module.scss';

export default defineComponent({
	name: 'RevisionsPage',
	setup() {
		const route = useRoute();
		const zoneId = computed(() => String(route.params.id || ''));

		const tab = ref<'revisions' | 'audit'>('revisions');
		const loading = ref(false);
		const rollingBackId = ref('');
		const revisions = ref<ZoneRevision[]>([]);
		const audits = ref<AuditLogEntry[]>([]);

		async function loadAll() {
			if (!zoneId.value) return;
			loading.value = true;
			try {
				const [revs, logs] = await Promise.all([
					client.listRevisions({
						zoneId: zoneId.value,
						limit: BigInt(50),
						$select: SELECT.revision,
					}),
					client.listAuditLogs({
						zoneId: zoneId.value,
						limit: BigInt(50),
						$select: SELECT.auditLog,
					}),
				]);
				revisions.value = revs as unknown as ZoneRevision[];
				audits.value = logs as unknown as AuditLogEntry[];
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				loading.value = false;
			}
		}

		onMounted(() => void loadAll());
		watch(zoneId, () => void loadAll());

		async function doRollback(rev: ZoneRevision) {
			if (
				!window.confirm(
					t(
						`确定回滚到 Serial ${String(rev.newSerial)} 的快照吗？系统将生成新的递增 Serial 并推送到 NSD。`,
						`Roll back to Serial ${String(rev.newSerial)}? A new incremented SOA serial will be published to NSD.`,
					),
				)
			) {
				return;
			}
			rollingBackId.value = rev.id;
			try {
				const updated = await client.rollbackRevision({
					zoneId: zoneId.value,
					revisionId: rev.id,
					$select: SELECT.zoneDetail,
				});
				notify(
					t(
						`已回滚到历史快照，当前最新 Serial ${String(updated.serial)}`,
						`Rolled back cleanly · new Serial ${String(updated.serial)}`,
					),
				);
				await Promise.all([loadAll(), loadZoneDetail(zoneId.value), refreshOverview()]);
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				rollingBackId.value = '';
			}
		}

		return () => {
			const zone = activeZone.value;
			return (
				<div class={p.page}>
					<div class={p.pageHeader}>
						<div>
							<h1>
								{zone
									? t(`版本历史与审计日志 · ${zone.name}`, `Revisions & Audit · ${zone.name}`)
									: t('版本历史与审计日志', 'Revisions & Audit')}
							</h1>
							<p class={p.subtitle}>
								{t(
									'每次 DNS 变更均留存不可变 ZoneRevision 快照与增量 RR Diff，支持一键回滚并自动触发 NSD IXFR/Reload。',
									'Every DNS mutation records an immutable ZoneRevision snapshot and RR diff with one-click rollback.',
								)}
							</p>
						</div>
						<div class={p.headerActions}>
							<Button
								variant={tab.value === 'revisions' ? 'default' : 'outline'}
								size="sm"
								onClick={() => (tab.value = 'revisions')}
							>
								<History size={14} />
								{t(`版本快照 (${revisions.value.length})`, `Revisions (${revisions.value.length})`)}
							</Button>
							<Button
								variant={tab.value === 'audit' ? 'default' : 'outline'}
								size="sm"
								onClick={() => (tab.value = 'audit')}
							>
								<FileClock size={14} />
								{t(`审计日志 (${audits.value.length})`, `Audit Log (${audits.value.length})`)}
							</Button>
							<Button variant="outline" size="sm" loading={loading.value} onClick={() => void loadAll()}>
								<RefreshCw size={14} />
								{t('刷新', 'Refresh')}
							</Button>
						</div>
					</div>

					{tab.value === 'revisions' ? (
						revisions.value.length === 0 ? (
							<div class={p.panel}>
								<div class={p.emptyState}>
									<History size={32} />
									<h3>{t('暂无版本记录', 'No revisions yet')}</h3>
								</div>
							</div>
						) : (
							<div style={{ display: 'flex', flexDirection: 'column', gap: '12px' }}>
								{revisions.value.map((rev, idx) => (
									<div key={rev.id} class={p.panel}>
										<div class={p.panelHeader}>
											<div style={{ display: 'flex', alignItems: 'center', gap: '10px', flexWrap: 'wrap' }}>
												<span class={p.typeBadge}>
													{String(rev.oldSerial)} → {String(rev.newSerial)}
												</span>
												<strong>{rev.summary}</strong>
												{idx === 0 && <span class={p.pillOk}>{t('当前生效', 'Latest')}</span>}
											</div>
											<div style={{ display: 'flex', alignItems: 'center', gap: '10px' }}>
												<span style={{ fontSize: '12px', color: 'var(--cf-muted)' }}>
													{rev.actor} · {new Date(rev.createdAt).toLocaleString()}
												</span>
												{idx > 0 && (
													<Button
														variant="outline"
														size="xs"
														loading={rollingBackId.value === rev.id}
														onClick={() => void doRollback(rev)}
													>
														<RotateCcw size={13} />
														{t('回滚到此版本', 'Rollback')}
													</Button>
												)}
											</div>
										</div>
										{(rev.addedLines.length > 0 || rev.deletedLines.length > 0) && (
											<div class={p.panelBody} style={{ gap: '6px' }}>
												{rev.deletedLines.map((line, i) => (
													<div key={`d-${i}`} class={p.diffDel}>
														- {line}
													</div>
												))}
												{rev.addedLines.map((line, i) => (
													<div key={`a-${i}`} class={p.diffAdd}>
														+ {line}
													</div>
												))}
											</div>
										)}
									</div>
								))}
							</div>
						)
					) : (
						<div class={p.panel}>
							<div class={p.tableWrap}>
								<table class={p.table}>
									<thead>
										<tr>
											<th>{t('时间', 'Time')}</th>
											<th>{t('动作', 'Action')}</th>
											<th>{t('操作者', 'Actor')}</th>
											<th>{t('摘要', 'Summary')}</th>
										</tr>
									</thead>
									<tbody>
										{audits.value.length === 0 ? (
											<tr>
												<td colspan={4} style={{ textAlign: 'center', padding: '24px', color: 'var(--cf-muted)' }}>
													{t('暂无审计日志', 'No audit entries')}
												</td>
											</tr>
										) : (
											audits.value.map((a) => (
												<tr key={a.id}>
													<td class={p.mono} style={{ whiteSpace: 'nowrap' }}>
														{new Date(a.createdAt).toLocaleString()}
													</td>
													<td>
														<span class={p.typeBadge}>{a.action}</span>
													</td>
													<td class={p.mono}>{a.actor}</td>
													<td>{a.summary}</td>
												</tr>
											))
										)}
									</tbody>
								</table>
							</div>
						</div>
					)}
				</div>
			);
		};
	},
});
