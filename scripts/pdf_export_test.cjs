'use strict';
const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const root = path.resolve(__dirname, '..');
function browser() {
    const context = vm.createContext({ console, Blob, atob, btoa, TextEncoder, TextDecoder, setTimeout, clearTimeout, navigator: { userAgent: 'PDF compatibility test' } });
    context.window = context;
    context.self = context;
    for (const asset of ['jspdf-4.2.1/jspdf.umd.min.js', 'jspdf-autotable-5.0.9/jspdf.plugin.autotable.min.js']) {
        vm.runInContext(fs.readFileSync(path.join(root, 'web/vendor', asset), 'utf8'), context, { filename: asset });
    }
    assert.equal(context.jspdf.jsPDF.version, '4.2.1');
    const saved = [];
    context.jspdf.jsPDF.API.save = function (filename) {
        saved.push({ filename, document: this, bytes: Buffer.from(this.output('arraybuffer')) });
        return this;
    };
    context.showToast = message => { throw new Error(message); };
    return { context, saved };
}

function loadExport(context, page) {
    const html = fs.readFileSync(path.join(root, page), 'utf8');
    const declaration = html.match(/^([\t ]*)function downloadPDFReport\(\) \{[\s\S]*?^\1\}[\t ]*\r?$/m);
    assert.ok(declaration, 'PDF export function not found');
    vm.runInContext(declaration[0], context, { filename: page + ':PDF-export' });
}

const present = { dateLabel: '19/11/2026', dateKey: '2026-11-19', empDisplay: 'Persona di prova', empId: 10, entrata: '08:00', uscita: '17:00', inizio_pausa: '12:00', fine_pausa: '13:00', hoursDisplay: '8:00', balanceDisplay: '0:00', isEmpty: false, isHoliday: false };
const absent = { dateLabel: '18/11/2026', dateKey: '2026-11-18', empDisplay: 'Persona assente', empId: 11, hoursDisplay: '0:00', balanceDisplay: '-8:00', isEmpty: true, isHoliday: false };
function assertPDF(saved, expectedRows) {
    assert.equal(saved.length, 1);
    assert.match(saved[0].filename, /^Report_.*\.pdf$/);
    assert.equal(saved[0].bytes.subarray(0, 5).toString(), '%PDF-');
    assert.ok(saved[0].bytes.length > 1000);
    assert.equal(saved[0].document.lastAutoTable.body.length, expectedRows);
    assert.ok(saved[0].document.getNumberOfPages() >= 1);
}

test('employee PDF export works with the bundled browser builds', () => {
    const { context, saved } = browser();
    Object.assign(context, { globalEmployeeRecords: [present, absent], currentName: 'Mario Test', document: { getElementById: () => ({ textContent: 'Novembre 2026' }) } });
    loadExport(context, 'index.html');
    context.downloadPDFReport();
    assertPDF(saved, 2);
});

for (const currentTab of ['daily', 'period']) {
    test(`admin ${currentTab} PDF export works with the bundled browser builds`, () => {
        const { context, saved } = browser();
        Object.assign(context, {
            currentTab, globalFilteredData: [present, absent], globalSummaryData: [present, absent],
            adminName: 'Admin Test', storedAdminId: '10', currentFilterDate: new Date('2026-11-19T12:00:00Z'),
            customRangeStart: null, customRangeEnd: null,
            document: { getElementById: () => ({ textContent: 'Tutti i dipendenti' }) },
            calculateWorkedMinutes: row => row.isEmpty ? 0 : 480,
            getPeriodTheoretical: () => ({ theoreticalMins: 480, theoreticalDays: 1 }),
            getCustomHolidayDescription: () => '', escapeHtml: value => value,
            formatDateLocal: () => '2026-11-19', minutesToHHMM: value => `${Math.floor(value / 60)}:${String(value % 60).padStart(2, '0')}`
        });
        loadExport(context, 'admin.html');
        context.downloadPDFReport();
        assertPDF(saved, 2);
    });
}
