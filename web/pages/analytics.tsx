import { computed, defineComponent, onMounted, ref, watch } from 'vue';
import { useRoute } from 'vue-router';
import { BarChart3, RefreshCw } from '@lucide/vue';
import { Button } from '@/components/ui/button';
import { activeZone, client, errorMessage, notify, SELECT, t, type AnalyticsReport, type QueryLogReport } from '@/lib/api';
import p from '@/styles/pages.module.scss';

const RANGES = ['1h', '6h', '24h', '7d'] as const;

export default defineComponent({
	name: 'AnalyticsPage',
	setup() {
		const route = useRoute();
		const zoneId = computed(() => (typeof route.params.id === 'string' ? route.params.id : null));
		const range = ref<string>('24h');
		const loading = ref(false);
		const report = ref<AnalyticsReport>();
		const queryLogs = ref<QueryLogReport>();

		async function loadAnalytics() {
			loading.value = true;
			try {
				const zFilter = zoneId.value && activeZone.value?.name ? activeZone.value.name : null;
				const [an, ql] = await Promise.all([
					client.getAnalytics({
						zoneId: zoneId.value,
						range: range.value,
						$select: SELECT.analytics,
					}),
					client.listQueryLogs({
						zoneName: zFilter,
						limit: BigInt(30),
						$select: SELECT.queryLogReport,
					}),
				]);
				report.value = an as unknown as AnalyticsReport;
				queryLogs.value = ql as unknown as QueryLogReport;
			} catch (err) {
				notify(errorMessage(err), true);
			} finally {
				loading.value = false;
			}
		}

		onMounted(() => void loadAnalytics());
		watch([zoneId, range], () => void loadAnalytics());

		function formatShortTime(ts: string): string {
			const d = new Date(ts);
			if (Number.isNaN(d.getTime())) return ts;
			return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
		}

		return () => {
			const r = report.value;
			const series = r?.series ?? [];
			const maxQueries = Math.max(1, ...series.map((pt) => Number(pt.queries)));
			const maxQtype = Math.max(1, ...(r?.qtypes ?? []).map((b) => Number(b.count)));
			const maxRcode = Math.max(1, ...(r?.rcodes ?? []).map((b) => Number(b.count)));

			const chartW = 760;
			const chartH = 190;
			const padX = 16;
			const padY = 18;
			const usableW = chartW - padX * 2;
			const usableH = chartH - padY * 2;

			const coords = series.map((pt, idx) => {
				const x = series.length <= 1 ? padX + usableW / 2 : padX + (idx / (series.length - 1)) * usableW;
				const y = padY + usableH - (Number(pt.queries) / maxQueries) * usableH;
				return { x, y, pt };
			});

			const linePath = coords.map((c, i) => `${i === 0 ? 'M' : 'L'} ${c.x.toFixed(1)} ${c.y.toFixed(1)}`).join(' ');
			const areaPath =
				coords.length > 0
					? `${linePath} L ${coords[coords.length - 1].x.toFixed(1)} ${(padY + usableH).toFixed(1)} L ${coords[0].x.toFixed(1)} ${(padY + usableH).toFixed(1)} Z`
					: '';

			return (
				<div class={p.page}>
					<div class={p.pageHeader}>
						<div>
							<h1>
								{r?.zoneName && r.zoneName !== 'all'
									? t(`DNS 流量分析 · ${r.zoneName}`, `DNS Analytics · ${r.zoneName}`)
									: t('全局 DNS 流量分析', 'Global DNS Analytics')}
							</h1>
							<p class={p.subtitle}>
								{t(
									'查看实时 DNS 查询量、记录类型、响应状态与传输协议分布。',
									'Monitor DNS query volume, record types, response codes, and transport breakdown.',
								)}
							</p>
						</div>
						<div class={p.headerActions}>
							{RANGES.map((rg) => (
								<Button
									key={rg}
									variant={range.value === rg ? 'default' : 'outline'}
									size="xs"
									onClick={() => (range.value = rg)}
								>
									{rg}
								</Button>
							))}
							<Button variant="outline" size="xs" loading={loading.value} onClick={() => void loadAnalytics()}>
								<RefreshCw size={13} />
								{t('刷新', 'Refresh')}
							</Button>
						</div>
					</div>

					<div class={p.kpiGrid}>
						<div class={p.kpiCard}>
							<span>{t('查询总数', 'Total Queries')}</span>
							<strong>{String(r?.totalQueries ?? 0)}</strong>
							<small>{t(`时间窗口 ${range.value}`, `Window ${range.value}`)}</small>
						</div>
						<div class={p.kpiCard}>
							<span>{t('平均 QPS', 'Avg QPS')}</span>
							<strong>{(r?.avgQps ?? 0).toFixed(2)}</strong>
							<small>{t('每秒权威应答速率', 'Authoritative queries/sec')}</small>
						</div>
						<div class={p.kpiCard}>
							<span>NXDOMAIN / SERVFAIL</span>
							<strong>
								{(r?.nxdomainRate ?? 0).toFixed(1)}% / {(r?.servfailRate ?? 0).toFixed(1)}%
							</strong>
							<small>{t('异常响应占比', 'Error response ratios')}</small>
						</div>
						<div class={p.kpiCard}>
							<span>{t('传输协议 (UDP / TCP / DoT)', 'Transport (UDP / TCP / DoT)')}</span>
							<strong style={{ fontSize: '16px' }}>
								{String(r?.udpQueries ?? 0)} / {String(r?.tcpQueries ?? 0)} / {String(r?.tlsQueries ?? 0)}
							</strong>
							<small>
								IPv4: {String(r?.ipv4Queries ?? 0)} · IPv6: {String(r?.ipv6Queries ?? 0)}
							</small>
						</div>
					</div>

					<div class={p.panel}>
						<div class={p.panelHeader}>
							<div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
								<BarChart3 size={17} />
								<h2>{t('查询趋势 (Queries Over Time)', 'Query Volume Over Time')}</h2>
							</div>
							<span class={p.mono} style={{ color: 'var(--cf-muted)', fontSize: '12px' }}>
								{series.length} {t('个采样点', 'samples')}
							</span>
						</div>
						<div class={p.panelBody}>
							{series.length === 0 ? (
								<div class={p.emptyState}>
									<p>{t('暂无查询数据，域名收到 DNS 解析请求后将自动展示趋势图。', 'No query data yet. Analytics will appear automatically as DNS queries arrive.')}</p>
								</div>
							) : (
								<div>
									<svg
										viewBox={`0 0 ${chartW} ${chartH}`}
										style={{ width: '100%', height: '210px', display: 'block' }}
										role="img"
										aria-label={t('DNS 查询趋势图', 'DNS query trend chart')}
									>
										<defs>
											<linearGradient id="nsdAreaGrad" x1="0" y1="0" x2="0" y2="1">
												<stop offset="0%" stop-color="var(--cf-accent)" stop-opacity="0.28" />
												<stop offset="100%" stop-color="var(--cf-accent)" stop-opacity="0.02" />
											</linearGradient>
										</defs>
										<line
											x1={padX}
											y1={padY + usableH}
											x2={chartW - padX}
											y2={padY + usableH}
											stroke="var(--cf-border)"
											stroke-width="1"
										/>
										{areaPath && <path d={areaPath} fill="url(#nsdAreaGrad)" />}
										{linePath && (
											<path
												d={linePath}
												fill="none"
												stroke="var(--cf-accent)"
												stroke-width="2.2"
												stroke-linecap="round"
												stroke-linejoin="round"
											/>
										)}
										{coords.map((c, idx) => (
											<circle key={idx} cx={c.x} cy={c.y} r="3.5" fill="var(--cf-accent)">
												<title>{`${formatShortTime(c.pt.timestamp)} · ${String(c.pt.queries)} queries (${c.pt.qps.toFixed(2)} QPS)`}</title>
											</circle>
										))}
									</svg>
									<div style={{ display: 'flex', justifyContent: 'space-between', fontSize: '11.5px', color: 'var(--cf-muted)', marginTop: '4px' }}>
										<span>{formatShortTime(series[0].timestamp)}</span>
										<span>{t(`峰值 ${maxQueries} 次查询`, `Peak ${maxQueries} queries`)}</span>
										<span>{formatShortTime(series[series.length - 1].timestamp)}</span>
									</div>
								</div>
							)}
						</div>
					</div>

					<div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(300px, 1fr))', gap: '16px' }}>
						<div class={p.panel}>
							<div class={p.panelHeader}>
								<h2>{t('查询类型分布 (QTYPE)', 'Query Types (QTYPE)')}</h2>
							</div>
							<div class={p.panelBody}>
								{(r?.qtypes ?? []).length === 0 ? (
									<span style={{ color: 'var(--cf-muted)', fontSize: '13px' }}>{t('暂无数据', 'No data')}</span>
								) : (
									r!.qtypes.map((b) => {
										const pct = Math.max(4, Math.round((Number(b.count) / maxQtype) * 100));
										return (
											<div key={b.label} style={{ display: 'flex', alignItems: 'center', gap: '10px' }}>
												<span class={p.typeBadge} style={{ minWidth: '64px' }}>
													{b.label}
												</span>
												<div class={p.barTrack}>
													<div class={p.barFill} style={{ width: `${pct}%` }} />
												</div>
												<strong class={p.mono} style={{ minWidth: '48px', textAlign: 'right' }}>
													{String(b.count)}
												</strong>
											</div>
										);
									})
								)}
							</div>
						</div>

						<div class={p.panel}>
							<div class={p.panelHeader}>
								<h2>{t('响应码分布 (RCODE)', 'Response Codes (RCODE)')}</h2>
							</div>
							<div class={p.panelBody}>
								{(r?.rcodes ?? []).length === 0 ? (
									<span style={{ color: 'var(--cf-muted)', fontSize: '13px' }}>{t('暂无数据', 'No data')}</span>
								) : (
									r!.rcodes.map((b) => {
										const pct = Math.max(4, Math.round((Number(b.count) / maxRcode) * 100));
										const barColor =
											b.label === 'NOERROR'
												? 'var(--cf-success)'
												: b.label === 'NXDOMAIN'
													? 'var(--cf-orange)'
													: 'var(--cf-danger)';
										return (
											<div key={b.label} style={{ display: 'flex', alignItems: 'center', gap: '10px' }}>
												<span class={p.mono} style={{ minWidth: '88px', fontWeight: 600 }}>
													{b.label}
												</span>
												<div class={p.barTrack}>
													<div class={p.barFill} style={{ width: `${pct}%`, background: barColor }} />
												</div>
												<strong class={p.mono} style={{ minWidth: '48px', textAlign: 'right' }}>
													{String(b.count)}
												</strong>
											</div>
										);
									})
								)}
							</div>
						</div>
					</div>

					{queryLogs.value?.enabled && (
						<>
							<div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(300px, 1fr))', gap: '16px' }}>
								<div class={p.panel}>
									<div class={p.panelHeader}>
										<h2>{t('热门查询域名', 'Top Queried Domains')}</h2>
									</div>
									<div class={p.panelBody}>
										{queryLogs.value.topDomains.length === 0 ? (
											<span style={{ color: 'var(--cf-muted)', fontSize: '13px' }}>{t('暂无记录', 'No queries yet')}</span>
										) : (
											queryLogs.value.topDomains.map((b) => {
												const maxD = Math.max(1, ...queryLogs.value!.topDomains.map((x) => Number(x.count)));
												const pct = Math.max(4, Math.round((Number(b.count) / maxD) * 100));
												return (
													<div key={b.label} style={{ display: 'flex', alignItems: 'center', gap: '10px' }}>
														<span class={p.mono} style={{ minWidth: '160px', overflow: 'hidden', textOverflow: 'ellipsis' }}>
															{b.label}
														</span>
														<div class={p.barTrack}>
															<div class={p.barFill} style={{ width: `${pct}%` }} />
														</div>
														<strong class={p.mono} style={{ minWidth: '40px', textAlign: 'right' }}>
															{String(b.count)}
														</strong>
													</div>
												);
											})
										)}
									</div>
								</div>

								<div class={p.panel}>
									<div class={p.panelHeader}>
										<h2>{t('活跃来源客户端', 'Top Client IPs')}</h2>
									</div>
									<div class={p.panelBody}>
										{queryLogs.value.topClients.length === 0 ? (
											<span style={{ color: 'var(--cf-muted)', fontSize: '13px' }}>{t('暂无记录', 'No clients yet')}</span>
										) : (
											queryLogs.value.topClients.map((b) => {
												const maxC = Math.max(1, ...queryLogs.value!.topClients.map((x) => Number(x.count)));
												const pct = Math.max(4, Math.round((Number(b.count) / maxC) * 100));
												return (
													<div key={b.label} style={{ display: 'flex', alignItems: 'center', gap: '10px' }}>
														<span class={p.mono} style={{ minWidth: '140px' }}>
															{b.label}
														</span>
														<div class={p.barTrack}>
															<div class={p.barFill} style={{ width: `${pct}%` }} />
														</div>
														<strong class={p.mono} style={{ minWidth: '40px', textAlign: 'right' }}>
															{String(b.count)}
														</strong>
													</div>
												);
											})
										)}
									</div>
								</div>
							</div>

							<div class={p.panel}>
								<div class={p.panelHeader}>
									<h2>{t('最近实时查询日志', 'Recent Live Queries')}</h2>
									<span style={{ fontSize: '12px', color: 'var(--cf-muted)' }}>
										{t(`已缓冲 ${String(queryLogs.value.totalBuffered)} 条`, `${String(queryLogs.value.totalBuffered)} buffered`)}
									</span>
								</div>
								<div class={p.tableWrap}>
									<table class={p.table}>
										<thead>
											<tr>
												<th>{t('时间', 'Time')}</th>
												<th>{t('客户端 IP', 'Client IP')}</th>
												<th>{t('查询域名', 'Domain')}</th>
												<th>{t('类型', 'Type')}</th>
												<th>{t('协议', 'Protocol')}</th>
												<th>{t('结果', 'Status')}</th>
											</tr>
										</thead>
										<tbody>
											{queryLogs.value.entries.length === 0 ? (
												<tr>
													<td colspan={6} style={{ textAlign: 'center', padding: '18px', color: 'var(--cf-muted)' }}>
														{t('等待实时查询日志…', 'Waiting for live DNS queries…')}
													</td>
												</tr>
											) : (
												queryLogs.value.entries.map((entry, idx) => (
													<tr key={idx}>
														<td class={p.mono} style={{ whiteSpace: 'nowrap' }}>
															{new Date(entry.timestamp).toLocaleTimeString()}
														</td>
														<td class={p.mono}>{entry.clientIp || '-'}</td>
														<td class={p.mono} style={{ fontWeight: 600 }}>
															{entry.qname}
														</td>
														<td>
															<span class={p.typeBadge}>{entry.qtype}</span>
														</td>
														<td class={p.mono}>{entry.protocol}</td>
														<td>
															<span class={entry.rcode === 'NOERROR' ? p.pillOk : entry.rcode === 'NXDOMAIN' ? p.pillWarn : p.pillErr}>
																{entry.rcode || '-'}
															</span>
														</td>
													</tr>
												))
											)}
										</tbody>
									</table>
								</div>
							</div>
						</>
					)}
				</div>
			);
		};
	},
});
