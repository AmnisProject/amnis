// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

'use strict';
'require view';
'require rpc';
'require fs';
'require ui';

var callServiceList = rpc.declare({
	object: 'service',
	method: 'list',
	params: ['name'],
	expect: { '': {} }
});

var callRcInit = rpc.declare({
	object: 'rc',
	method: 'init',
	params: ['name', 'action'],
	expect: { '': {} }
});

return view.extend({
	load: function() {
		return Promise.all([
			L.resolveDefault(callServiceList('amnis'), {}),
			L.resolveDefault(fs.trimmed('/var/run/amnis-webui.port'), '')
		]);
	},

	handleServiceAction: function(action) {
		ui.showModal(_('Amnis'), [
			E('p', { 'class': 'spinning' }, _('Executing service action: %s…').format(action))
		]);
		return callRcInit('amnis', action).then(function() {
			window.setTimeout(function() {
				ui.hideModal();
				window.location.reload();
			}, 900);
		}).catch(function(err) {
			ui.hideModal();
			ui.addNotification(null, E('p', _('Service action failed: %s').format(err.message || err)), 'error');
		});
	},

	render: function(data) {
		var svcData = (data[0] && data[0].amnis && data[0].amnis.instances) ? data[0].amnis.instances : {};
		var running = false;
		var pid = null;
		Object.keys(svcData).forEach(function(k) {
			if (svcData[k] && svcData[k].running) {
				running = true;
				pid = svcData[k].pid || null;
			}
		});

		var portRaw = (data[1] || '').trim();
		var webuiActive = /^[0-9]{2,5}$/.test(portRaw);
		var port = webuiActive ? portRaw : '9780';
		var webuiURL = 'http://' + window.location.hostname + ':' + port + '/';

		var statusText = running
			? _('Running') + (pid ? ' (PID ' + pid + ')' : '')
			: _('Stopped');

		var openBtn = E('button', {
			'class': 'btn cbi-button cbi-button-action',
			'style': 'margin-right: 8px;',
			'click': function() {
				window.open(webuiURL, '_blank', 'noopener,noreferrer');
			}
		}, _('Open Amnis WebUI (%s)').format(':' + port));

		var hint = webuiActive
			? E('p', { 'class': 'cbi-value-description' }, _('Amnis WebUI is listening on %s (LAN-only, opens in a new tab).').format(webuiURL))
			: E('p', { 'class': 'cbi-value-description' }, [
				_('Amnis WebUI is disabled by default. Enable it over SSH with: '),
				E('code', {}, 'amnis webui enable')
			]);

		return E('div', { 'class': 'cbi-map' }, [
			E('h2', {}, _('Amnis — Policy Router')),
			E('div', { 'class': 'cbi-map-descr' },
				_('Policy-based AmneziaWG 3.1+ VPN routing & DNS micro-proxy daemon (fw4 / nftables).')),
			E('div', { 'class': 'cbi-section' }, [
				E('div', { 'class': 'cbi-section-node' }, [
					E('div', { 'class': 'cbi-value' }, [
						E('label', { 'class': 'cbi-value-title' }, _('Daemon Status')),
						E('div', { 'class': 'cbi-value-field' }, [
							E('strong', { 'style': running ? 'color: #0f8a7b;' : 'color: #d97706;' }, statusText)
						])
					]),
					E('div', { 'class': 'cbi-value' }, [
						E('label', { 'class': 'cbi-value-title' }, _('Control Panel')),
						E('div', { 'class': 'cbi-value-field' }, [
							openBtn,
							hint
						])
					]),
					E('div', { 'class': 'cbi-value' }, [
						E('label', { 'class': 'cbi-value-title' }, _('Service Control')),
						E('div', { 'class': 'cbi-value-field' }, [
							E('button', {
								'class': 'btn cbi-button cbi-button-apply',
								'style': 'margin-right: 8px;',
								'click': ui.createHandlerFn(this, 'handleServiceAction', 'start')
							}, _('Start')),
							E('button', {
								'class': 'btn cbi-button cbi-button-reload',
								'style': 'margin-right: 8px;',
								'click': ui.createHandlerFn(this, 'handleServiceAction', 'restart')
							}, _('Restart')),
							E('button', {
								'class': 'btn cbi-button cbi-button-reset',
								'click': ui.createHandlerFn(this, 'handleServiceAction', 'stop')
							}, _('Stop'))
						])
					])
				])
			])
		]);
	},

	handleSaveApply: null,
	handleSave: null,
	handleReset: null
});
