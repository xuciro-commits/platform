/// <reference types="vite/client" />

declare module "virtual:stylex:runtime";
declare module "*.bcmap?url" {
  const src: string;
  export default src;
}
