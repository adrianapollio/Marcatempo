Browser dependencies bundled with Marcatempo

jsPDF 4.2.1, jsPDF-AutoTable 5.0.9, Flatpickr 4.6.13.
Files originate from the official npm package tarballs. Before extraction,
each tarball's SHA-512 was checked against the registry's dist.integrity.
manifest.json records archive provenance and the SHA-256 of each copied file.
License notices are retained alongside the assets.

These files are embedded in the Go executable and served under /vendor/.
No npm runtime or CDN script requests are required by the deployed app.
When updating, verify package integrity and run the PDF export compatibility
checks as well as the Go tests before changing both portal pages.
