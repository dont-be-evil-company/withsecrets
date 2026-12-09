declare module "ini" {
  interface IniParseResult {
    [key: string]: string | IniParseResult;
  }
  function parse(text: string): IniParseResult;
  const ini: {
    parse: typeof parse;
  };
  export default ini;
}
