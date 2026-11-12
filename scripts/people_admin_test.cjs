// Run with node --test scripts/people_admin_test.cjs; requires jsdom in NODE_PATH.
'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { JSDOM } = require('jsdom');
const root = path.resolve(__dirname, '..');
const html = fs.readFileSync(path.join(root, 'people_admin.html'), 'utf8');
const script = fs.readFileSync(path.join(root, 'people_admin.js'), 'utf8');
const settle = () => new Promise(resolve => setImmediate(resolve));
const candidate = { employeeId: 10, displayName: '<img src=x onerror=alert(1)>', status: 'new_profile', cardSerial: 100, version: 'v'.repeat(64), observations: [{ deviceId: 3, cardSerial: 100, lastSeenAt: 1794387600 }], history: [], conflictingProfiles: false };
const response = (body, status = 200) => ({ ok: status >= 200 && status < 300, status, json: async () => body });
async function page(t, intercept = () => undefined) {
    const dom = new JSDOM(html, { url: 'https://marcatempo.test/people-admin', runScripts: 'outside-only' });
    t.after(() => dom.window.close());
    const w = dom.window;
    w.HTMLDialogElement.prototype.showModal = function () { this.open = true; };
    w.HTMLDialogElement.prototype.close = function () { this.open = false; };
    const calls = [];
    w.fetch = async (url, options) => {
        calls.push({ url, options });
        const intercepted = intercept(url, options);
        if (intercepted !== undefined) return intercepted;
        if (url === '/api/auth/session') return response({ isSystemAdmin: true });
        if (url.includes('/candidates?')) return response({ items: [candidate], nextAfter: null });
        if (url.endsWith('/audit')) return response({ items: [] });
        if (url.includes('/people?')) return response({ items: [{ displayName: 'Persona registrata', personKey: 'PERSON-A', isActive: false, currentBadge: 20 }], hasMore: false });
        if (url.endsWith('/preview')) return response({ command: { ...JSON.parse(options.body), operationId: 'saved-operation' }, person: { displayName: 'Persona nuova' }, createPerson: true, close: [], keep: null, affectedRecords: 1, affectedRawRecords: 1, fingerprint: 'f'.repeat(64), warnings: [] });
        if (url.endsWith('/confirm')) return response({ displayName: 'Persona nuova' });
        throw new Error('Unexpected route ' + url);
    };
    w.eval(script);
    await settle();
    const $ = id => w.document.getElementById(id);
    const fill = () => {
        w.document.querySelector('.candidate').click();
        $('display-name').value = 'Persona nuova'; $('effective-at').value = '2026-11-01T08:00:00'; $('effective-offset').value = '+01:00';
    };
    const preview = async () => { $('person-form').dispatchEvent(new w.Event('submit', { cancelable: true })); await settle(); };
    return { dom, w, $, calls, fill, preview };
}
test('system role and disabled module keep the workspace inaccessible', async t => {
    for (const denied of ['role', 'disabled']) {
        const p = await page(t, url => {
            if (denied === 'role' && url === '/api/auth/session') return response({ isSystemAdmin: false });
            if (denied === 'disabled' && url.includes('/candidates?')) return response({ title: 'Gestione persone non attiva' }, 503);
        });
        assert.equal(p.$('workspace').hidden, true);
        assert.match(p.$('message').textContent, denied === 'role' ? /System Admin/ : /non attiva/);
    }
});
test('names are literal text; existing-person selection sends the stable key', async t => {
    const p = await page(t); p.fill();
    assert.equal(p.w.document.querySelectorAll('img').length, 0);
    assert.equal(p.$('selected-name').textContent, candidate.displayName);
    const existing = p.w.document.querySelector('input[value="existing"]'); existing.checked = true; existing.dispatchEvent(new p.w.Event('change', { bubbles: true }));
    assert.equal(p.$('display-name').required, false); assert.equal(p.$('person-key').required, true);
    p.$('search-people').click(); await settle();
    p.$('person-key').value = 'PERSON-A'; p.$('reactivate').checked = true;
    await p.preview();
    const command = JSON.parse(p.calls.find(c => c.url.endsWith('/preview')).options.body);
    assert.equal(command.personKey, 'PERSON-A'); assert.equal(command.displayName, ''); assert.equal(command.reactivate, true);
    assert.equal(command.effectiveAt, '2026-11-01T08:00:00+01:00');
});
test('uncertain confirmation retries the identical operation and ignores double clicks', async t => {
    let attempts = 0, finish;
    const p = await page(t, url => {
        if (!url.endsWith('/confirm')) return;
        attempts++;
        if (attempts === 1) return Promise.reject(new Error('Connection lost'));
        return new Promise(resolve => { finish = () => resolve(response({ displayName: 'Persona nuova' })); });
    });
    p.fill(); await p.preview();
    p.$('confirm-button').click(); await settle();
    assert.equal(p.$('preview-dialog').open, true);
    assert.equal(p.$('confirm-button').disabled, false);
    p.$('confirm-button').click(); p.$('confirm-button').click(); await settle();
    assert.equal(attempts, 2);
    const writes = p.calls.filter(c => c.url.endsWith('/confirm'));
    assert.equal(writes[0].options.body, writes[1].options.body);
    finish(); await settle();
    assert.equal(p.$('preview-dialog').open, false);
    assert.match(p.$('message').textContent, /registrata/);
});
test('late previews cannot confirm a form edited while the request was running', async t => {
    let finish;
    const p = await page(t, url => url.endsWith('/preview') ? new Promise(resolve => { finish = resolve; }) : undefined);
    p.fill(); await p.preview();
    p.$('display-name').value = 'Changed'; p.$('display-name').dispatchEvent(new p.w.Event('input', { bubbles: true }));
    finish(response({})); await settle();
    assert.equal(p.$('preview-dialog').open, false); assert.equal(p.$('confirm-button').disabled, true);
});
test('empty filtered pages can still advance to later candidates', async t => {
    const p = await page(t, url => url.includes('/candidates?') ? response(url.includes('after=100') ? { items: [candidate], nextAfter: null } : { items: [], nextAfter: 100 }) : undefined);
    assert.equal(p.$('more-candidates').hidden, false);
    p.$('more-candidates').click(); await settle();
    assert.equal(p.w.document.querySelectorAll('.candidate').length, 1);
    assert.equal(p.$('more-candidates').hidden, true);
});
