import type { Metadata } from "next";
import ManageClient from "./ManageClient";
export const metadata: Metadata = { title: "Catalogue Manager", robots: { index: false, follow: false } };
export default function ManagePage() { return <ManageClient />; }
