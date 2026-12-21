import { createRouter, createWebHistory } from 'vue-router';
import AnalyticsPage from '@/pages/analytics';
import ClusterPage from '@/pages/cluster';
import RecordsPage from '@/pages/records';
import RevisionsPage from '@/pages/revisions';
import SettingsPage from '@/pages/settings';
import ZonesPage from '@/pages/zones';

export function createPanelRouter() {
	return createRouter({
		history: createWebHistory(),
		routes: [
			{ path: '/', name: 'zones', component: ZonesPage },
			{ path: '/zones/:id/records', name: 'records', component: RecordsPage },
			{ path: '/zones/:id/settings', name: 'settings', component: SettingsPage },
			{ path: '/zones/:id/analytics', name: 'analytics', component: AnalyticsPage },
			{ path: '/zones/:id/revisions', name: 'revisions', component: RevisionsPage },
			{ path: '/analytics', name: 'global-analytics', component: AnalyticsPage },
			{ path: '/cluster', name: 'cluster', component: ClusterPage },
		],
	});
}
