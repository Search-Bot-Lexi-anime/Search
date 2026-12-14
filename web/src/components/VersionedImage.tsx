"use client";
import type {ImgHTMLAttributes} from "react";
import {useVersionedAsset} from "@/lib/assetRevisions";
export default function VersionedImage({src,...props}:Omit<ImgHTMLAttributes<HTMLImageElement>,"src">&{src?:string|null}){
 const resolved=useVersionedAsset(src);
 return <img {...props} src={resolved||undefined}/>;
}
