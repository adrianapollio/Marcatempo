'use strict';
(() => {
    const $ = id => document.getElementById(id);
    const state = { candidates: [], selected: null, next: null, preview: null, saving: false, listGeneration: 0, peopleGeneration: 0, formGeneration: 0 };
    const apiBase = '/api/system/people-onboarding/';
    const statuses = { new_profile: 'Nuovo profilo', history_to_review: 'Storico da verificare', profile_changed: 'Profilo modificato', conflicting_profiles: 'Badge discordanti tra terminali', ambiguous_history: 'Assegnazioni sovrapposte', inactive_person: 'Persona inattiva da verificare' };
    function element(tag, text, className) { const el = document.createElement(tag); if (text !== undefined) el.textContent = text; if (className) el.className = className; return el; }
    function message(text, type = '') { $('message').textContent = text; $('message').className = type; }
    function date(value) { return new Date(typeof value === 'number' ? value * 1000 : value).toLocaleString('it-IT', { timeZone: 'Europe/Rome', dateStyle: 'short', timeStyle: 'medium' }); }
    async function api(path, options = {}) {
        const response = await fetch(path.startsWith('/') ? path : apiBase + path, { credentials: 'same-origin', ...options });
        let body; try { body = await response.json(); } catch { body = {}; }
        if (!response.ok) { const error = new Error(body.title || body.message || 'Richiesta non completata'); error.status = response.status; error.code = body.code; if (response.status === 401) $('access').hidden = false; throw error; }
        return body;
    }
    const post = (path, body) => api(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
    function invalidatePreview() { state.formGeneration++; state.preview = null; $('confirm-button').disabled = true; }
    function mode() { return document.querySelector('input[name="mode"]:checked').value; }
    function updateMode() { const existing = mode() === 'existing'; $('new-person-fields').hidden = existing; $('existing-person-fields').hidden = !existing; $('display-name').required = !existing; $('person-key').required = existing; invalidatePreview(); }
    function renderCandidates() {
        $('candidates').replaceChildren(); $('candidate-count').textContent = String(state.candidates.length);
        if (!state.candidates.length) $('candidates').append(element('p', state.next !== null ? 'Nessun profilo da completare in questa pagina. Puoi scorrere i successivi.' : 'Nessuna identità da completare in questa ricerca.', 'empty'));
        for (const c of state.candidates) {
            const button = element('button', undefined, 'candidate' + (state.selected?.employeeId === c.employeeId ? ' active' : ''));
            button.type = 'button'; button.append(element('span', c.displayName || 'Nome da verificare'), element('small', 'ID Anviz ' + c.employeeId + ' · ' + (statuses[c.status] || c.status)));
            button.addEventListener('click', () => select(c)); $('candidates').append(button);
        }
        $('more-candidates').hidden = state.next === null;
    }
    async function loadCandidates(append = false) {
        const generation = ++state.listGeneration; const values = new URLSearchParams({ q: $('candidate-query').value.trim() });
        if (append && state.next !== null) values.set('after', state.next);
        const body = await api('candidates?' + values);
        if (generation !== state.listGeneration) return;
        state.candidates = append ? state.candidates.concat(body.items) : body.items; state.next = body.nextAfter;
        renderCandidates();
    }
    function select(c) {
        if (state.saving) return;
        state.selected = c; invalidatePreview(); $('selection-empty').hidden = true; $('selection').hidden = false;
        $('selected-name').textContent = c.displayName || 'Profilo da completare'; $('selected-id').textContent = 'ID Anviz ' + c.employeeId;
        $('person-form').reset(); $('display-name').value = /^(senza nome|nome vuoto)/i.test(c.displayName) ? '' : c.displayName;
        $('card-serial').value = c.cardSerial === null ? '' : String(c.cardSerial); $('effective-at').value = '';
        $('effective-offset').value = new Intl.DateTimeFormat('it-IT', { timeZone: 'Europe/Rome', timeZoneName: 'shortOffset' }).formatToParts(new Date()).some(p => p.type === 'timeZoneName' && /2/.test(p.value)) ? '+02:00' : '+01:00';
        $('observations').replaceChildren();
        for (const o of c.observations) $('observations').append(element('p', 'Terminale ' + o.deviceId + ' · Badge ' + (o.cardSerial ?? 'non disponibile') + ' · Rilevato il ' + date(o.lastSeenAt)));
        if (!c.observations.length) $('observations').append(element('p', 'Profilo già presente nell’applicazione. Acquisisci i profili Anviz per recuperarne il seriale, oppure inseriscilo dopo averlo verificato.'));
        if (c.conflictingProfiles) $('observations').append(element('p', 'I terminali riportano dati discordanti: allinea i profili e acquisiscili nuovamente prima di procedere.', 'warning'));
        $('badge-history').replaceChildren();
        for (const a of c.history) $('badge-history').append(element('p', a.displayName + ' · Badge ' + a.cardSerial + ' · dal ' + date(a.from) + (a.to === null ? ' · aperta' : ' al ' + date(a.to)) + (a.voidedAt !== null ? ' · annullata' : ''), 'history-row'));
        if (!c.history.length) $('badge-history').append(element('p', 'Nessuna assegnazione precedente registrata per questo ID.'));
        updateMode(); $('preview-button').disabled = c.conflictingProfiles; renderCandidates();
    }
    async function searchPeople() {
        const generation = ++state.peopleGeneration;
        const body = await api('people?' + new URLSearchParams({ q: $('person-query').value.trim() }));
        if (generation !== state.peopleGeneration) return;
        $('person-key').replaceChildren(element('option', 'Seleziona una persona')); $('person-key').firstChild.value = '';
        for (const p of body.items) { const option = element('option', p.displayName + (p.currentBadge === null ? '' : ' · ID Anviz ' + p.currentBadge) + (p.isActive ? '' : ' · inattiva')); option.value = p.personKey; $('person-key').append(option); }
        $('people-more').hidden = !body.hasMore; invalidatePreview();
    }
    function command() {
        let wall = $('effective-at').value; if (wall.length === 16) wall += ':00';
        return { employeeId: state.selected.employeeId, candidateVersion: state.selected.version, mode: mode(), personKey: mode() === 'existing' ? $('person-key').value : '', displayName: mode() === 'new' ? $('display-name').value.trim() : '', cardSerial: $('card-serial').value.trim(), effectiveAt: wall + $('effective-offset').value, reactivate: mode() === 'existing' && $('reactivate').checked, note: $('note').value.trim() };
    }
    function summary(label, value) { const p = element('p', undefined, 'summary-line'); p.append(element('strong', label), document.createTextNode(value)); return p; }
    async function preview(event) {
        event.preventDefault(); if (!state.selected || state.saving) return;
        const generation = state.formGeneration; $('preview-button').disabled = true;
        try {
            const plan = await post('preview', command()); if (generation !== state.formGeneration) return;
            state.preview = plan; const area = $('preview-content'); area.replaceChildren();
            area.append(summary(plan.createPerson ? 'Nuova persona' : 'Persona esistente', plan.person.displayName), summary('Badge', plan.command.cardSerial + ' · ID Anviz ' + plan.command.employeeId), summary('Assegnazione valida dal', date(plan.command.effectiveAt)), summary('Modifiche', plan.close.length + ' assegnazioni da chiudere · ' + (plan.keep ? 'assegnazione attuale conservata' : 'una nuova assegnazione')), summary('Marcature da questa data', plan.affectedRecords + ' registrate · ' + plan.affectedRawRecords + ' originali hardware'));
            for (const a of plan.close) area.append(element('p', 'Chiusura: ' + a.displayName + ' · ID Anviz ' + a.employeeId + ' · badge ' + a.cardSerial));
            for (const warning of plan.warnings) area.append(element('p', warning, 'warning'));
            $('confirm-button').disabled = false; $('confirm-button').textContent = 'Conferma registrazione'; $('preview-dialog').showModal();
        } catch (error) { message(error.message, 'error'); if (error.status === 409) await loadCandidates(false).catch(() => {}); }
        finally { $('preview-button').disabled = !!state.selected?.conflictingProfiles; }
    }
    async function confirm() {
        if (!state.preview || state.saving) return;
        state.saving = true; $('confirm-button').disabled = true; $('cancel-preview').disabled = true;
        try {
            const result = await post('confirm', { ...state.preview.command, expectedPlan: state.preview.fingerprint });
            $('preview-dialog').close(); state.preview = null; state.selected = null; $('selection').hidden = true; $('selection-empty').hidden = false;
            message('Identità di ' + result.displayName + ' registrata. Le marcature originali sono conservate.', 'success');
            try { await Promise.all([loadCandidates(false), loadAudit()]); }
            catch { message('Registrazione salvata. L’elenco non è stato aggiornato: ricarica la pagina per consultarlo.', 'success'); }
        } catch (error) {
            message(error.message, 'error');
            if (error.status === 409 || error.status === 400) { state.preview = null; $('preview-dialog').close(); await loadCandidates(false).catch(() => {}); }
            else $('confirm-button').textContent = 'Riprova la stessa conferma';
        } finally { state.saving = false; $('confirm-button').disabled = !state.preview; $('cancel-preview').disabled = false; }
    }
    async function loadAudit() {
        const body = await api('audit'); $('audit-list').replaceChildren();
        if (!body.items.length) $('audit-list').append(element('p', 'Nessuna registrazione eseguita da questa funzione.', 'hint'));
        for (const item of body.items) { const row = element('div', undefined, 'audit-item'); row.append(element('p', item.displayName + ' · ID Anviz ' + item.employeeId), element('small', date(item.createdAt) + ' · ' + item.actor + ' · ' + item.result.closedAssignments + ' assegnazioni chiuse')); $('audit-list').append(row); }
    }
    async function syncProfiles() {
        const button = $('sync-profiles'); button.disabled = true;
        try {
            const accepted = await post('/api/admin/sync-now?scope=staff', {});
            if (!accepted.success) throw new Error(accepted.message || 'Acquisizione non avviata');
            message('Acquisizione dei profili Anviz in corso…');
            for (let attempt = 0; attempt < 150; attempt++) {
                await new Promise(resolve => setTimeout(resolve, 2000));
                const status = await api('/api/admin/sync-status');
                if (!status.running) { await loadCandidates(false); if (status.errors) throw new Error('Acquisizione conclusa con errori: alcuni profili potrebbero non essere aggiornati.'); message('Acquisizione conclusa. Verifica le identità da completare.', 'success'); return; }
            }
            throw new Error('Acquisizione ancora in corso. Puoi tornare a questa pagina al termine.');
        } catch (error) { message(error.message, 'error'); }
        finally { button.disabled = false; }
    }
    $('candidate-search').addEventListener('submit', event => { event.preventDefault(); loadCandidates(false).catch(e => message(e.message, 'error')); });
    $('more-candidates').addEventListener('click', () => loadCandidates(true).catch(e => message(e.message, 'error')));
    $('search-people').addEventListener('click', () => searchPeople().catch(e => message(e.message, 'error')));
    $('person-query').addEventListener('keydown', event => { if (event.key === 'Enter') { event.preventDefault(); searchPeople().catch(e => message(e.message, 'error')); } });
    $('person-form').addEventListener('submit', preview); $('person-form').addEventListener('input', invalidatePreview); $('person-form').addEventListener('change', invalidatePreview);
    document.querySelectorAll('input[name="mode"]').forEach(input => input.addEventListener('change', updateMode));
    $('confirm-button').addEventListener('click', confirm); $('cancel-preview').addEventListener('click', () => { if (!state.saving) $('preview-dialog').close(); });
    $('preview-dialog').addEventListener('cancel', event => { if (state.saving) event.preventDefault(); }); $('sync-profiles').addEventListener('click', syncProfiles);
    async function init() {
        try { const session = await api('/api/auth/session'); if (!session.isSystemAdmin) { $('access').hidden = false; throw new Error('Questa funzione richiede l’accesso System Admin.'); } await Promise.all([loadCandidates(), loadAudit()]); $('workspace').hidden = false; message('Seleziona un profilo e verifica a chi appartiene il badge.'); }
        catch (error) { message(error.message, 'error'); }
    }
    init();
})();
