import type { Metadata } from "next";
import ManageClient from "./ManageClient";
import SectionsManageClient from "./SectionsManageClient";
export const metadata: Metadata = { title: "Catalogue Manager", robots: { index: false, follow: false } };
export default async function ManagePage({ searchParams }: { searchParams: Promise<{section?: string}> }) {
 const {section} = await searchParams;
 return section && ["ongoing","popular","new","picks","movies","hero"].includes(section) ? <SectionsManageClient section={section}/> : <ManageClient/>;
}
