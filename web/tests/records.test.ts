import { mount } from '@vue/test-utils';
import { describe, expect, it } from 'vitest';
import ProxyToggle from '@/components/proxy-toggle';
import RecordEditor from '@/components/record-editor';
import { setLanguage } from '@/lib/i18n';
import type { ZoneDetail } from '@/lib/api';

const mockZone: ZoneDetail = {
	id: 'zone-1',
	name: 'example.test',
	pattern: 'default',
	paused: false,
	serial: 2026122101n,
	primaryNs: 'ns1.example.test',
	adminEmail: 'hostmaster.example.test',
	soaRefresh: 7200n,
	soaRetry: 900n,
	soaExpire: 1209600n,
	soaMinimum: 300n,
	defaultTtl: 300n,
	flattenMode: 'apex',
	proxyIpv4Pool: ['198.51.100.77'],
	proxyIpv6Pool: ['2001:db8::77'],
	proxyCnameTarget: '',
	catalogEnabled: true,
	catalogGroup: 'default',
	dnssecEnabled: false,
	nameservers: ['ns1.example.test', 'ns2.example.test'],
	recordCount: 3n,
	proxiedCount: 1n,
	syncStatus: 'synced',
	nodeStatuses: [],
	updatedAt: '2026-12-21T08:00:00Z',
};

describe('ProxyToggle', () => {
	it('toggles orange cloud state when proxiable', async () => {
		setLanguage('en');
		const wrapper = mount(ProxyToggle, {
			props: { proxied: false, proxiable: true },
		});
		expect(wrapper.text()).toContain('DNS only');
		await wrapper.find('button').trigger('click');
		expect(wrapper.emitted('toggle')).toEqual([[true]]);
	});

	it('renders static badge for non-proxiable record types', () => {
		setLanguage('en');
		const wrapper = mount(ProxyToggle, {
			props: { proxied: false, proxiable: false },
		});
		expect(wrapper.find('button').exists()).toBe(false);
		expect(wrapper.text()).toContain('DNS only');
	});
});

describe('RecordEditor', () => {
	it('updates Cloudflare natural-language summary sentence for proxied A record and emits save payload', async () => {
		setLanguage('en');
		const wrapper = mount(RecordEditor, {
			props: { zone: mockZone },
		});

		const inputs = wrapper.findAll('input');
		await inputs[0].setValue('app');
		await inputs[1].setValue('10.0.0.8');

		// Toggle Orange Cloud on
		await wrapper.findComponent(ProxyToggle).find('button').trigger('click');

		expect(wrapper.text()).toContain('app.example.test points to 10.0.0.8');
		expect(wrapper.text()).toContain('198.51.100.77');

		await wrapper.find('form').trigger('submit');
		const emitted = wrapper.emitted('save');
		expect(emitted).toBeTruthy();
		expect(emitted![0][0]).toMatchObject({
			name: 'app',
			recordType: 'A',
			content: '10.0.0.8',
			proxied: true,
			ttl: 1,
		});
	});

	it('displays CNAME apex flattening notice and serializes structured CAA record', async () => {
		setLanguage('en');
		const wrapper = mount(RecordEditor, {
			props: { zone: mockZone },
		});

		const typeSelect = wrapper.find('select');
		await typeSelect.setValue('CNAME');
		await wrapper.findAll('input')[0].setValue('@');
		await wrapper.findAll('input')[1].setValue('cdn.provider.test');
		expect(wrapper.text()).toContain('automatic CNAME Flattening enabled');

		await typeSelect.setValue('CAA');
		await wrapper.find('form').trigger('submit');
		const emitted = wrapper.emitted('save');
		expect(emitted).toBeTruthy();
		expect(emitted![0][0]).toMatchObject({
			name: '@',
			recordType: 'CAA',
			content: '0 issue "letsencrypt.org"',
			proxied: false,
		});
	});
});
