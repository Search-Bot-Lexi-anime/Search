import type { Metadata } from "next";
import MiniAppClient from "./MiniAppClient";
export const metadata: Metadata = { title: "Anime Mini App", description: "Discover anime, save favourites and open Telegram watch links." };
export default function MiniAppPage(){return <MiniAppClient/>}
