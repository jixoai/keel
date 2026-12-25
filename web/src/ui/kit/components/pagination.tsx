// C4 · Pagination — slice 2A: re-exported from Solid Glass (issue #519).
//
// Solid Glass's Pagination is a data API (`page`, `pageCount`,
// `onPageChange`, `siblingCount`, `previousLabel`, `nextLabel`) instead of the
// old `PaginationContent` / `PaginationItem` / `PaginationLink` compound. The
// kit had zero product call sites; the gallery now renders the data API
// (web/kit/kit-manifest.tsx). The removed compound exports are recorded in the
// change spec.
export { Pagination } from "../../solid-glass";
