// @bun
var __defProp = Object.defineProperty;
var __returnValue = (v) => v;
function __exportSetter(name, newValue) {
  this[name] = __returnValue.bind(null, newValue);
}
var __export = (target, all) => {
  for (var name in all)
    __defProp(target, name, {
      get: all[name],
      enumerable: !0,
      configurable: !0,
      set: __exportSetter.bind(all, name)
    });
};

// ../../node_modules/acorn/dist/acorn.mjs
var exports_acorn = {};
__export(exports_acorn, {
  Node: () => Node,
  Parser: () => Parser,
  Position: () => Position,
  SourceLocation: () => SourceLocation,
  TokContext: () => TokContext,
  Token: () => Token,
  TokenType: () => TokenType,
  defaultOptions: () => defaultOptions,
  getLineInfo: () => getLineInfo,
  isIdentifierChar: () => isIdentifierChar,
  isIdentifierStart: () => isIdentifierStart,
  isNewLine: () => isNewLine,
  keywordTypes: () => keywords,
  lineBreak: () => lineBreak,
  lineBreakG: () => lineBreakG,
  nonASCIIwhitespace: () => nonASCIIwhitespace,
  parse: () => parse,
  parseExpressionAt: () => parseExpressionAt,
  tokContexts: () => types,
  tokTypes: () => types$1,
  tokenizer: () => tokenizer,
  version: () => version
});
var astralIdentifierCodes = [509, 0, 227, 0, 150, 4, 294, 9, 1368, 2, 2, 1, 6, 3, 41, 2, 5, 0, 166, 1, 574, 3, 9, 9, 7, 9, 32, 4, 318, 1, 31, 4, 33, 15, 71, 10, 50, 3, 123, 2, 54, 14, 32, 10, 3, 1, 11, 3, 46, 10, 8, 0, 46, 9, 7, 2, 37, 13, 2, 9, 6, 1, 45, 0, 13, 2, 49, 13, 9, 3, 2, 11, 83, 11, 7, 0, 3, 0, 158, 11, 6, 9, 7, 3, 56, 1, 2, 6, 3, 1, 3, 2, 10, 0, 11, 1, 3, 6, 4, 4, 68, 8, 2, 0, 3, 0, 2, 3, 2, 4, 2, 0, 15, 1, 83, 17, 10, 9, 5, 0, 82, 19, 13, 9, 214, 6, 3, 8, 28, 1, 83, 16, 16, 9, 82, 12, 9, 9, 7, 19, 58, 14, 5, 9, 243, 14, 166, 9, 71, 5, 2, 1, 3, 3, 2, 0, 2, 1, 13, 9, 120, 6, 3, 6, 4, 0, 29, 9, 41, 6, 2, 3, 9, 0, 10, 10, 47, 15, 199, 7, 137, 9, 54, 7, 2, 7, 17, 9, 57, 21, 2, 13, 123, 5, 4, 0, 2, 1, 2, 6, 2, 0, 9, 9, 49, 4, 2, 1, 2, 4, 9, 9, 55, 9, 7, 0, 259, 3, 10, 1, 2, 0, 49, 6, 4, 4, 14, 10, 5350, 0, 7, 14, 11465, 27, 2343, 9, 87, 9, 39, 4, 60, 6, 26, 9, 535, 9, 470, 0, 2, 54, 8, 3, 82, 0, 12, 1, 19628, 1, 4178, 9, 519, 45, 3, 22, 481, 1, 61, 4, 4, 5, 9, 7, 3, 6, 31, 3, 149, 2, 12, 2, 9, 1, 3, 0, 33, 1, 1357, 49, 513, 54, 5, 49, 9, 0, 15, 0, 23, 4, 2, 14, 1361, 6, 2, 16, 3, 6, 2, 1, 2, 4, 101, 0, 161, 6, 10, 9, 357, 0, 62, 13, 499, 13, 245, 1, 2, 9, 233, 0, 3, 0, 8, 1, 6, 0, 475, 6, 110, 6, 6, 9, 4759, 9, 787719, 239], astralIdentifierStartCodes = [0, 11, 2, 25, 2, 18, 2, 1, 2, 14, 3, 13, 35, 122, 70, 52, 268, 28, 4, 48, 48, 31, 14, 29, 6, 37, 11, 29, 3, 35, 5, 7, 2, 4, 43, 157, 19, 35, 5, 35, 5, 39, 9, 51, 13, 10, 2, 14, 2, 6, 2, 1, 2, 10, 2, 14, 2, 6, 2, 1, 4, 51, 13, 310, 10, 21, 11, 7, 25, 5, 2, 41, 2, 13, 65, 5, 3, 0, 2, 43, 2, 1, 4, 0, 3, 22, 11, 22, 10, 30, 66, 18, 2, 1, 11, 21, 11, 25, 7, 25, 39, 55, 7, 1, 65, 0, 16, 3, 2, 2, 2, 28, 43, 28, 4, 28, 36, 7, 2, 27, 28, 53, 11, 21, 11, 18, 14, 17, 111, 72, 56, 50, 14, 50, 14, 35, 39, 27, 10, 22, 251, 41, 7, 1, 17, 5, 18, 21, 18, 28, 11, 0, 9, 21, 43, 17, 47, 20, 28, 22, 13, 52, 58, 1, 3, 0, 14, 44, 33, 24, 27, 35, 30, 0, 3, 0, 9, 34, 4, 0, 13, 47, 15, 3, 22, 0, 2, 0, 36, 17, 2, 24, 20, 1, 64, 6, 2, 0, 2, 3, 2, 14, 2, 9, 8, 46, 39, 7, 3, 1, 3, 21, 2, 6, 2, 1, 2, 4, 4, 0, 19, 0, 13, 4, 31, 9, 2, 0, 3, 0, 2, 37, 2, 0, 26, 0, 2, 0, 45, 52, 19, 3, 21, 2, 31, 47, 21, 1, 2, 0, 185, 46, 42, 3, 37, 47, 21, 0, 60, 42, 14, 0, 72, 26, 38, 6, 186, 43, 117, 63, 32, 7, 3, 0, 3, 7, 2, 1, 2, 23, 16, 0, 2, 0, 95, 7, 3, 38, 17, 0, 2, 0, 29, 0, 11, 39, 8, 0, 22, 0, 12, 45, 20, 0, 19, 72, 18, 0, 182, 32, 32, 8, 2, 36, 18, 0, 50, 29, 113, 6, 2, 1, 2, 37, 22, 0, 26, 5, 2, 1, 2, 31, 15, 0, 24, 43, 22, 0, 239, 18, 16, 0, 2, 12, 2, 33, 125, 0, 80, 921, 103, 111, 6, 206, 13, 310, 2314, 96, 16, 1071, 18, 5, 26, 3994, 6, 582, 6842, 29, 1763, 568, 8, 30, 18, 78, 18, 29, 19, 47, 17, 3, 32, 20, 6, 18, 433, 44, 212, 63, 33, 24, 3, 24, 45, 74, 6, 0, 67, 12, 65, 1, 2, 0, 15, 4, 10, 7386, 37, 33, 96, 114, 14, 913, 15, 50, 7710, 3, 2, 6, 2, 1, 2, 296, 10, 0, 30, 2, 3, 0, 15, 4, 8, 395, 2309, 106, 6, 12, 4, 8, 8, 9, 5991, 84, 2, 70, 2, 1, 3, 0, 3, 1, 3, 3, 2, 11, 2, 0, 2, 6, 2, 64, 2, 3, 3, 7, 2, 6, 2, 27, 2, 3, 2, 4, 2, 0, 4, 6, 2, 340, 2, 24, 2, 24, 2, 30, 2, 24, 2, 30, 2, 24, 2, 30, 2, 24, 2, 30, 2, 24, 2, 7, 1845, 129, 15, 6, 55, 50, 49, 61, 147, 44, 11, 6, 17, 0, 322, 29, 19, 43, 485, 27, 229, 29, 3, 0, 208, 30, 2, 2, 2, 1, 2, 6, 3, 4, 10, 1, 225, 6, 2, 3, 2, 1, 2, 14, 2, 196, 60, 67, 8, 0, 1205, 3, 2, 26, 2, 1, 2, 0, 3, 0, 2, 9, 2, 3, 2, 0, 2, 0, 7, 0, 5, 0, 2, 0, 2, 0, 2, 2, 2, 1, 2, 0, 3, 0, 2, 0, 2, 0, 2, 0, 2, 0, 2, 1, 2, 0, 3, 3, 2, 6, 2, 3, 2, 3, 2, 0, 2, 9, 2, 16, 6, 2, 2, 4, 2, 16, 4421, 42719, 33, 4382, 2, 5773, 3, 7472, 16, 621, 2467, 541, 1507, 4938, 6, 8489, 39815, 11327], nonASCIIidentifierChars = "\u200C\u200D\xB7\u0300-\u036F\u0387\u0483-\u0487\u0591-\u05BD\u05BF\u05C1\u05C2\u05C4\u05C5\u05C7-\u05C9\u0610-\u061A\u064B-\u0669\u0670\u06D6-\u06DC\u06DF-\u06E4\u06E7\u06E8\u06EA-\u06ED\u06F0-\u06F9\u0711\u0730-\u074A\u07A6-\u07B0\u07C0-\u07C9\u07EB-\u07F3\u07FD\u0816-\u0819\u081B-\u0823\u0825-\u0827\u0829-\u082D\u0859-\u085B\u0897-\u089F\u08CA-\u08E1\u08E3-\u0903\u093A-\u093C\u093E-\u094F\u0951-\u0957\u0962\u0963\u0966-\u096F\u0981-\u0983\u09BC\u09BE-\u09C4\u09C7\u09C8\u09CB-\u09CD\u09D7\u09E2\u09E3\u09E6-\u09EF\u09FE\u0A01-\u0A03\u0A3C\u0A3E-\u0A42\u0A47\u0A48\u0A4B-\u0A4D\u0A51\u0A66-\u0A71\u0A75\u0A81-\u0A83\u0ABC\u0ABE-\u0AC5\u0AC7-\u0AC9\u0ACB-\u0ACD\u0AE2\u0AE3\u0AE6-\u0AEF\u0AFA-\u0AFF\u0B01-\u0B03\u0B3C\u0B3E-\u0B44\u0B47\u0B48\u0B4B-\u0B4D\u0B53-\u0B57\u0B62\u0B63\u0B66-\u0B6F\u0B82\u0BBE-\u0BC2\u0BC6-\u0BC8\u0BCA-\u0BCD\u0BD7\u0BE6-\u0BEF\u0C00-\u0C04\u0C3C\u0C3E-\u0C44\u0C46-\u0C48\u0C4A-\u0C4D\u0C55\u0C56\u0C62\u0C63\u0C66-\u0C6F\u0C81-\u0C83\u0CBC\u0CBE-\u0CC4\u0CC6-\u0CC8\u0CCA-\u0CCD\u0CD5\u0CD6\u0CE2\u0CE3\u0CE6-\u0CEF\u0CF3\u0D00-\u0D03\u0D3B\u0D3C\u0D3E-\u0D44\u0D46-\u0D48\u0D4A-\u0D4D\u0D57\u0D62\u0D63\u0D66-\u0D6F\u0D81-\u0D83\u0DCA\u0DCF-\u0DD4\u0DD6\u0DD8-\u0DDF\u0DE6-\u0DEF\u0DF2\u0DF3\u0E31\u0E34-\u0E3A\u0E47-\u0E4E\u0E50-\u0E59\u0EB1\u0EB4-\u0EBC\u0EC8-\u0ECE\u0ED0-\u0ED9\u0F18\u0F19\u0F20-\u0F29\u0F35\u0F37\u0F39\u0F3E\u0F3F\u0F71-\u0F84\u0F86\u0F87\u0F8D-\u0F97\u0F99-\u0FBC\u0FC6\u102B-\u103E\u1040-\u1049\u1056-\u1059\u105E-\u1060\u1062-\u1064\u1067-\u106D\u1071-\u1074\u1082-\u108D\u108F-\u109D\u135D-\u135F\u1369-\u1371\u1712-\u1715\u1732-\u1734\u1752\u1753\u1772\u1773\u17B4-\u17D3\u17DD\u17E0-\u17E9\u180B-\u180D\u180F-\u1819\u18A9\u1920-\u192B\u1930-\u193B\u1946-\u194F\u19D0-\u19DA\u1A17-\u1A1B\u1A55-\u1A5E\u1A60-\u1A7C\u1A7F-\u1A89\u1A90-\u1A99\u1AB0-\u1ABD\u1ABF-\u1AF0\u1B00-\u1B04\u1B34-\u1B44\u1B50-\u1B59\u1B6B-\u1B73\u1B80-\u1B82\u1BA1-\u1BAD\u1BB0-\u1BB9\u1BE6-\u1BF3\u1C24-\u1C37\u1C40-\u1C49\u1C50-\u1C59\u1CD0-\u1CD2\u1CD4-\u1CE8\u1CED\u1CF4\u1CF7-\u1CF9\u1DC0-\u1DFF\u200C\u200D\u203F\u2040\u2054\u20D0-\u20DC\u20E1\u20E5-\u20F0\u2CEF-\u2CF1\u2D7F\u2DE0-\u2DFF\u302A-\u302F\u3099\u309A\u30FB\uA620-\uA629\uA66F\uA674-\uA67D\uA69E\uA69F\uA6F0\uA6F1\uA802\uA806\uA80B\uA823-\uA827\uA82C\uA880\uA881\uA8B4-\uA8C5\uA8D0-\uA8D9\uA8E0-\uA8F1\uA8FF-\uA909\uA926-\uA92D\uA947-\uA953\uA980-\uA983\uA9B3-\uA9C0\uA9D0-\uA9D9\uA9E5\uA9F0-\uA9F9\uAA29-\uAA36\uAA43\uAA4C\uAA4D\uAA50-\uAA59\uAA7B-\uAA7D\uAAB0\uAAB2-\uAAB4\uAAB7\uAAB8\uAABE\uAABF\uAAC1\uAAEB-\uAAEF\uAAF5\uAAF6\uABE3-\uABEA\uABEC\uABED\uABF0-\uABF9\uFB1E\uFE00-\uFE0F\uFE20-\uFE2F\uFE33\uFE34\uFE4D-\uFE4F\uFF10-\uFF19\uFF3F\uFF65", nonASCIIidentifierStartChars = "\xAA\xB5\xBA\xC0-\xD6\xD8-\xF6\xF8-\u02C1\u02C6-\u02D1\u02E0-\u02E4\u02EC\u02EE\u0370-\u0374\u0376\u0377\u037A-\u037D\u037F\u0386\u0388-\u038A\u038C\u038E-\u03A1\u03A3-\u03F5\u03F7-\u0481\u048A-\u052F\u0531-\u0556\u0558\u0559\u0560-\u0588\u058B\u058C\u05D0-\u05EA\u05EF-\u05F2\u0620-\u064A\u066E\u066F\u0671-\u06D3\u06D5\u06E5\u06E6\u06EE\u06EF\u06FA-\u06FC\u06FF\u0710\u0712-\u072F\u074D-\u07A5\u07B1\u07CA-\u07EA\u07F4\u07F5\u07FA\u0800-\u0815\u081A\u0824\u0828\u0840-\u0858\u0860-\u086A\u0870-\u0887\u0889-\u088F\u08A0-\u08C9\u0904-\u0939\u093D\u0950\u0958-\u0961\u0971-\u0980\u0985-\u098C\u098F\u0990\u0993-\u09A8\u09AA-\u09B0\u09B2\u09B6-\u09B9\u09BD\u09CE\u09DC\u09DD\u09DF-\u09E1\u09F0\u09F1\u09FC\u0A05-\u0A0A\u0A0F\u0A10\u0A13-\u0A28\u0A2A-\u0A30\u0A32\u0A33\u0A35\u0A36\u0A38\u0A39\u0A59-\u0A5C\u0A5E\u0A72-\u0A74\u0A85-\u0A8D\u0A8F-\u0A91\u0A93-\u0AA8\u0AAA-\u0AB0\u0AB2\u0AB3\u0AB5-\u0AB9\u0ABD\u0AD0\u0AE0\u0AE1\u0AF9\u0B05-\u0B0C\u0B0F\u0B10\u0B13-\u0B28\u0B2A-\u0B30\u0B32\u0B33\u0B35-\u0B39\u0B3D\u0B5C\u0B5D\u0B5F-\u0B61\u0B71\u0B83\u0B85-\u0B8A\u0B8E-\u0B90\u0B92-\u0B95\u0B99\u0B9A\u0B9C\u0B9E\u0B9F\u0BA3\u0BA4\u0BA8-\u0BAA\u0BAE-\u0BB9\u0BD0\u0C05-\u0C0C\u0C0E-\u0C10\u0C12-\u0C28\u0C2A-\u0C39\u0C3D\u0C58-\u0C5A\u0C5C\u0C5D\u0C60\u0C61\u0C80\u0C85-\u0C8C\u0C8E-\u0C90\u0C92-\u0CA8\u0CAA-\u0CB3\u0CB5-\u0CB9\u0CBD\u0CDC-\u0CDE\u0CE0\u0CE1\u0CF1\u0CF2\u0D04-\u0D0C\u0D0E-\u0D10\u0D12-\u0D3A\u0D3D\u0D4E\u0D54-\u0D56\u0D5F-\u0D61\u0D7A-\u0D7F\u0D85-\u0D96\u0D9A-\u0DB1\u0DB3-\u0DBB\u0DBD\u0DC0-\u0DC6\u0E01-\u0E30\u0E32\u0E33\u0E40-\u0E46\u0E81\u0E82\u0E84\u0E86-\u0E8A\u0E8C-\u0EA3\u0EA5\u0EA7-\u0EB0\u0EB2\u0EB3\u0EBD\u0EC0-\u0EC4\u0EC6\u0EDC-\u0EDF\u0F00\u0F40-\u0F47\u0F49-\u0F6C\u0F88-\u0F8C\u1000-\u102A\u103F\u1050-\u1055\u105A-\u105D\u1061\u1065\u1066\u106E-\u1070\u1075-\u1081\u108E\u10A0-\u10C5\u10C7\u10CD\u10D0-\u10FA\u10FC-\u1248\u124A-\u124D\u1250-\u1256\u1258\u125A-\u125D\u1260-\u1288\u128A-\u128D\u1290-\u12B0\u12B2-\u12B5\u12B8-\u12BE\u12C0\u12C2-\u12C5\u12C8-\u12D6\u12D8-\u1310\u1312-\u1315\u1318-\u135A\u1380-\u138F\u13A0-\u13F5\u13F8-\u13FD\u1401-\u166C\u166F-\u167F\u1681-\u169A\u16A0-\u16EA\u16EE-\u16F8\u1700-\u1711\u171F-\u1731\u1740-\u1751\u1760-\u176C\u176E-\u1770\u1780-\u17B3\u17D7\u17DC\u1820-\u1878\u1880-\u18A8\u18AA\u18B0-\u18F5\u1900-\u191E\u1950-\u196D\u1970-\u1974\u1980-\u19AB\u19B0-\u19C9\u1A00-\u1A16\u1A20-\u1A54\u1AA7\u1B05-\u1B33\u1B45-\u1B4C\u1B83-\u1BA0\u1BAE\u1BAF\u1BBA-\u1BE5\u1C00-\u1C23\u1C4D-\u1C4F\u1C5A-\u1C7D\u1C80-\u1C8A\u1C90-\u1CBA\u1CBD-\u1CBF\u1CE9-\u1CEC\u1CEE-\u1CF3\u1CF5\u1CF6\u1CFA\u1D00-\u1DBF\u1E00-\u1F15\u1F18-\u1F1D\u1F20-\u1F45\u1F48-\u1F4D\u1F50-\u1F57\u1F59\u1F5B\u1F5D\u1F5F-\u1F7D\u1F80-\u1FB4\u1FB6-\u1FBC\u1FBE\u1FC2-\u1FC4\u1FC6-\u1FCC\u1FD0-\u1FD3\u1FD6-\u1FDB\u1FE0-\u1FEC\u1FF2-\u1FF4\u1FF6-\u1FFC\u2071\u207F\u208F-\u209F\u2102\u2107\u210A-\u2113\u2115\u2118-\u211D\u2124\u2126\u2128\u212A-\u2139\u213C-\u213F\u2145-\u2149\u214E\u2160-\u2188\u2C00-\u2CE4\u2CEB-\u2CEE\u2CF2\u2CF3\u2D00-\u2D25\u2D27\u2D2D\u2D30-\u2D67\u2D6F\u2D80-\u2D96\u2DA0-\u2DA6\u2DA8-\u2DAE\u2DB0-\u2DB6\u2DB8-\u2DBE\u2DC0-\u2DC6\u2DC8-\u2DCE\u2DD0-\u2DD6\u2DD8-\u2DDE\u3005-\u3007\u3021-\u3029\u3031-\u3035\u3038-\u303C\u3041-\u3096\u309B-\u309F\u30A1-\u30FA\u30FC-\u30FF\u3105-\u312F\u3131-\u318E\u31A0-\u31BF\u31F0-\u31FF\u3400-\u4DBF\u4E00-\uA48C\uA4D0-\uA4FD\uA500-\uA60C\uA610-\uA61F\uA62A\uA62B\uA640-\uA66E\uA67F-\uA69D\uA6A0-\uA6EF\uA717-\uA71F\uA722-\uA788\uA78B-\uA7DD\uA7E2\uA7F1-\uA801\uA803-\uA805\uA807-\uA80A\uA80C-\uA822\uA840-\uA873\uA882-\uA8B3\uA8F2-\uA8F7\uA8FB\uA8FD\uA8FE\uA90A-\uA925\uA930-\uA946\uA960-\uA97C\uA984-\uA9B2\uA9CF\uA9E0-\uA9E4\uA9E6-\uA9EF\uA9FA-\uA9FE\uAA00-\uAA28\uAA40-\uAA42\uAA44-\uAA4B\uAA60-\uAA76\uAA7A\uAA7E-\uAAAF\uAAB1\uAAB5\uAAB6\uAAB9-\uAABD\uAAC0\uAAC2\uAADB-\uAADD\uAAE0-\uAAEA\uAAF2-\uAAF4\uAB01-\uAB06\uAB09-\uAB0E\uAB11-\uAB16\uAB20-\uAB26\uAB28-\uAB2E\uAB30-\uAB5A\uAB5C-\uAB69\uAB6C\uAB6D\uAB70-\uABE2\uAC00-\uD7A3\uD7B0-\uD7C6\uD7CB-\uD7FB\uF900-\uFA6D\uFA70-\uFAD9\uFB00-\uFB06\uFB13-\uFB17\uFB1D\uFB1F-\uFB28\uFB2A-\uFB36\uFB38-\uFB3C\uFB3E\uFB40\uFB41\uFB43\uFB44\uFB46-\uFBB1\uFBD3-\uFD3D\uFD50-\uFD8F\uFD92-\uFDC7\uFDF0-\uFDFB\uFE70-\uFE74\uFE76-\uFEFC\uFF21-\uFF3A\uFF41-\uFF5A\uFF66-\uFFBE\uFFC2-\uFFC7\uFFCA-\uFFCF\uFFD2-\uFFD7\uFFDA-\uFFDC", reservedWords = {
  3: "abstract boolean byte char class double enum export extends final float goto implements import int interface long native package private protected public short static super synchronized throws transient volatile",
  5: "class enum extends super const export import",
  6: "enum",
  strict: "implements interface let package private protected public static yield",
  strictBind: "eval arguments"
}, ecma5AndLessKeywords = "break case catch continue debugger default do else finally for function if return switch throw try var while with null true false instanceof typeof void delete new in this", keywords$1 = {
  5: ecma5AndLessKeywords,
  "5module": ecma5AndLessKeywords + " export import",
  6: ecma5AndLessKeywords + " const class extends export import super"
}, keywordRelationalOperator = /^in(stanceof)?$/, nonASCIIidentifierStart = new RegExp("[" + nonASCIIidentifierStartChars + "]"), nonASCIIidentifier = new RegExp("[" + nonASCIIidentifierStartChars + nonASCIIidentifierChars + "]");
function isInAstralSet(code, set) {
  var pos = 65536;
  for (var i = 0;i < set.length; i += 2) {
    if (pos += set[i], pos > code)
      return !1;
    if (pos += set[i + 1], pos >= code)
      return !0;
  }
  return !1;
}
function isIdentifierStart(code, astral) {
  if (code < 65)
    return code === 36;
  if (code < 91)
    return !0;
  if (code < 97)
    return code === 95;
  if (code < 123)
    return !0;
  if (code <= 65535)
    return code >= 170 && nonASCIIidentifierStart.test(String.fromCharCode(code));
  if (astral === !1)
    return !1;
  return isInAstralSet(code, astralIdentifierStartCodes);
}
function isIdentifierChar(code, astral) {
  if (code < 48)
    return code === 36;
  if (code < 58)
    return !0;
  if (code < 65)
    return !1;
  if (code < 91)
    return !0;
  if (code < 97)
    return code === 95;
  if (code < 123)
    return !0;
  if (code <= 65535)
    return code >= 170 && nonASCIIidentifier.test(String.fromCharCode(code));
  if (astral === !1)
    return !1;
  return isInAstralSet(code, astralIdentifierStartCodes) || isInAstralSet(code, astralIdentifierCodes);
}
var TokenType = function(label, conf) {
  if (conf === void 0)
    conf = {};
  this.label = label, this.keyword = conf.keyword, this.beforeExpr = !!conf.beforeExpr, this.startsExpr = !!conf.startsExpr, this.isLoop = !!conf.isLoop, this.isAssign = !!conf.isAssign, this.prefix = !!conf.prefix, this.postfix = !!conf.postfix, this.binop = conf.binop || null, this.updateContext = null;
};
function binop(name, prec) {
  return new TokenType(name, { beforeExpr: !0, binop: prec });
}
var beforeExpr = { beforeExpr: !0 }, startsExpr = { startsExpr: !0 }, keywords = {};
function kw(name, options) {
  if (options === void 0)
    options = {};
  return options.keyword = name, keywords[name] = new TokenType(name, options);
}
var types$1 = {
  num: new TokenType("num", startsExpr),
  regexp: new TokenType("regexp", startsExpr),
  string: new TokenType("string", startsExpr),
  name: new TokenType("name", startsExpr),
  privateId: new TokenType("privateId", startsExpr),
  eof: new TokenType("eof"),
  bracketL: new TokenType("[", { beforeExpr: !0, startsExpr: !0 }),
  bracketR: new TokenType("]"),
  braceL: new TokenType("{", { beforeExpr: !0, startsExpr: !0 }),
  braceR: new TokenType("}"),
  parenL: new TokenType("(", { beforeExpr: !0, startsExpr: !0 }),
  parenR: new TokenType(")"),
  comma: new TokenType(",", beforeExpr),
  semi: new TokenType(";", beforeExpr),
  colon: new TokenType(":", beforeExpr),
  dot: new TokenType("."),
  question: new TokenType("?", beforeExpr),
  questionDot: new TokenType("?."),
  arrow: new TokenType("=>", beforeExpr),
  template: new TokenType("template"),
  invalidTemplate: new TokenType("invalidTemplate"),
  ellipsis: new TokenType("...", beforeExpr),
  backQuote: new TokenType("`", startsExpr),
  dollarBraceL: new TokenType("${", { beforeExpr: !0, startsExpr: !0 }),
  eq: new TokenType("=", { beforeExpr: !0, isAssign: !0 }),
  assign: new TokenType("_=", { beforeExpr: !0, isAssign: !0 }),
  incDec: new TokenType("++/--", { prefix: !0, postfix: !0, startsExpr: !0 }),
  prefix: new TokenType("!/~", { beforeExpr: !0, prefix: !0, startsExpr: !0 }),
  logicalOR: binop("||", 1),
  logicalAND: binop("&&", 2),
  bitwiseOR: binop("|", 3),
  bitwiseXOR: binop("^", 4),
  bitwiseAND: binop("&", 5),
  equality: binop("==/!=/===/!==", 6),
  relational: binop("</>/<=/>=", 7),
  bitShift: binop("<</>>/>>>", 8),
  plusMin: new TokenType("+/-", { beforeExpr: !0, binop: 9, prefix: !0, startsExpr: !0 }),
  modulo: binop("%", 10),
  star: binop("*", 10),
  slash: binop("/", 10),
  starstar: new TokenType("**", { beforeExpr: !0 }),
  coalesce: binop("??", 1),
  _break: kw("break"),
  _case: kw("case", beforeExpr),
  _catch: kw("catch"),
  _continue: kw("continue"),
  _debugger: kw("debugger"),
  _default: kw("default", beforeExpr),
  _do: kw("do", { isLoop: !0, beforeExpr: !0 }),
  _else: kw("else", beforeExpr),
  _finally: kw("finally"),
  _for: kw("for", { isLoop: !0 }),
  _function: kw("function", startsExpr),
  _if: kw("if"),
  _return: kw("return", beforeExpr),
  _switch: kw("switch"),
  _throw: kw("throw", beforeExpr),
  _try: kw("try"),
  _var: kw("var"),
  _const: kw("const"),
  _while: kw("while", { isLoop: !0 }),
  _with: kw("with"),
  _new: kw("new", { beforeExpr: !0, startsExpr: !0 }),
  _this: kw("this", startsExpr),
  _super: kw("super", startsExpr),
  _class: kw("class", startsExpr),
  _extends: kw("extends", beforeExpr),
  _export: kw("export"),
  _import: kw("import", startsExpr),
  _null: kw("null", startsExpr),
  _true: kw("true", startsExpr),
  _false: kw("false", startsExpr),
  _in: kw("in", { beforeExpr: !0, binop: 7 }),
  _instanceof: kw("instanceof", { beforeExpr: !0, binop: 7 }),
  _typeof: kw("typeof", { beforeExpr: !0, prefix: !0, startsExpr: !0 }),
  _void: kw("void", { beforeExpr: !0, prefix: !0, startsExpr: !0 }),
  _delete: kw("delete", { beforeExpr: !0, prefix: !0, startsExpr: !0 })
}, keywordMap = typeof Map === "function" ? new Map(Object.entries(keywords)) : null, getKeyword = keywordMap ? function(name) {
  return keywordMap.get(name);
} : function(name) {
  return keywords[name];
}, lineBreak = /\r\n?|\n|\u2028|\u2029/, lineBreakG = new RegExp(lineBreak.source, "g");
function isNewLine(code) {
  return code === 10 || code === 13 || code === 8232 || code === 8233;
}
function nextLineBreak(code, from, end) {
  if (end === void 0)
    end = code.length;
  for (var i = from;i < end; i++) {
    var next = code.charCodeAt(i);
    if (isNewLine(next))
      return i < end - 1 && next === 13 && code.charCodeAt(i + 1) === 10 ? i + 2 : i + 1;
  }
  return -1;
}
var nonASCIIwhitespace = /[\u1680\u2000-\u200a\u202f\u205f\u3000\ufeff]/, skipWhitespace = /(?:[\n\r\u2028\u2029]\s*(:?-->.*)?|\s|\/\/.*|<!--.*|\/\*[^]*?\*\/)*/g, skipWhitespaceModule = /(?:\s|\/\/.*|\/\*[^]*?\*\/)*/g;
function whitespaceRE(mod) {
  return mod ? skipWhitespaceModule : skipWhitespace;
}
var ref = Object.prototype, { hasOwnProperty, toString } = ref, hasOwn = Object.hasOwn || function(obj, propName) {
  return hasOwnProperty.call(obj, propName);
}, isArray = Array.isArray || function(obj) {
  return toString.call(obj) === "[object Array]";
}, regexpCache = Object.create(null);
function wordsRegexp(words) {
  return regexpCache[words] || (regexpCache[words] = new RegExp("^(?:" + words.replace(/ /g, "|") + ")$"));
}
function codePointToString(code) {
  if (code <= 65535)
    return String.fromCharCode(code);
  return code -= 65536, String.fromCharCode((code >> 10) + 55296, (code & 1023) + 56320);
}
var loneSurrogate = /(?:[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?:[^\uD800-\uDBFF]|^)[\uDC00-\uDFFF])/, Position = function(line, col) {
  this.line = line, this.column = col;
};
Position.prototype.offset = function(n) {
  return new Position(this.line, this.column + n);
};
var SourceLocation = function(p, start, end) {
  if (this.start = start, this.end = end, p.sourceFile !== null)
    this.source = p.sourceFile;
};
function getLineInfo(input, offset) {
  for (var line = 1, cur = 0;; ) {
    var nextBreak = nextLineBreak(input, cur, offset);
    if (nextBreak < 0)
      return new Position(line, offset - cur);
    ++line, cur = nextBreak;
  }
}
var defaultOptions = {
  ecmaVersion: null,
  sourceType: "script",
  strict: !1,
  onInsertedSemicolon: null,
  onTrailingComma: null,
  allowReserved: null,
  allowReturnOutsideFunction: !1,
  allowImportExportEverywhere: !1,
  allowAwaitOutsideFunction: null,
  allowSuperOutsideMethod: null,
  allowHashBang: !1,
  checkPrivateFields: !0,
  locations: !1,
  startLocation: null,
  onToken: null,
  onComment: null,
  ranges: !1,
  program: null,
  sourceFile: null,
  directSourceFile: null,
  preserveParens: !1
}, warnedAboutEcmaVersion = !1;
function getOptions(opts) {
  var options = {};
  for (var opt in defaultOptions)
    options[opt] = opts && hasOwn(opts, opt) ? opts[opt] : defaultOptions[opt];
  if (options.ecmaVersion === "latest")
    options.ecmaVersion = 1e8;
  else if (options.ecmaVersion == null) {
    if (!warnedAboutEcmaVersion && typeof console === "object" && console.warn)
      warnedAboutEcmaVersion = !0, console.warn(`Since Acorn 8.0.0, options.ecmaVersion is required.
Defaulting to 2020, but this will stop working in the future.`);
    options.ecmaVersion = 11;
  } else if (options.ecmaVersion >= 2015)
    options.ecmaVersion -= 2009;
  if (options.allowReserved == null)
    options.allowReserved = options.ecmaVersion < 5;
  if (!opts || opts.allowHashBang == null)
    options.allowHashBang = options.ecmaVersion >= 14;
  if (isArray(options.onToken)) {
    var tokens = options.onToken;
    options.onToken = function(token) {
      return tokens.push(token);
    };
  }
  if (isArray(options.onComment))
    options.onComment = pushComment(options, options.onComment);
  if (options.sourceType === "commonjs" && options.allowAwaitOutsideFunction)
    throw Error("Cannot use allowAwaitOutsideFunction with sourceType: commonjs");
  return options;
}
function pushComment(options, array) {
  return function(block, text, start, end, startLoc, endLoc) {
    var comment = {
      type: block ? "Block" : "Line",
      value: text,
      start,
      end
    };
    if (options.locations)
      comment.loc = new SourceLocation(this, startLoc, endLoc);
    if (options.ranges)
      comment.range = [start, end];
    array.push(comment);
  };
}
var SCOPE_TOP = 1, SCOPE_FUNCTION = 2, SCOPE_ASYNC = 4, SCOPE_GENERATOR = 8, SCOPE_ARROW = 16, SCOPE_SIMPLE_CATCH = 32, SCOPE_SUPER = 64, SCOPE_DIRECT_SUPER = 128, SCOPE_CLASS_STATIC_BLOCK = 256, SCOPE_CLASS_FIELD_INIT = 512, SCOPE_SWITCH = 1024, SCOPE_VAR = SCOPE_TOP | SCOPE_FUNCTION | SCOPE_CLASS_STATIC_BLOCK;
function functionFlags(async, generator) {
  return SCOPE_FUNCTION | (async ? SCOPE_ASYNC : 0) | (generator ? SCOPE_GENERATOR : 0);
}
var BIND_NONE = 0, BIND_VAR = 1, BIND_LEXICAL = 2, BIND_FUNCTION = 3, BIND_SIMPLE_CATCH = 4, BIND_OUTSIDE = 5, Parser = function(options, input, startPos) {
  this.options = options = getOptions(options), this.sourceFile = options.sourceFile, this.keywords = wordsRegexp(keywords$1[options.ecmaVersion >= 6 ? 6 : options.sourceType === "module" ? "5module" : 5]);
  var reserved = "";
  if (options.allowReserved !== !0) {
    if (reserved = reservedWords[options.ecmaVersion >= 6 ? 6 : options.ecmaVersion === 5 ? 5 : 3], options.sourceType === "module")
      reserved += " await";
  }
  this.reservedWords = wordsRegexp(reserved);
  var reservedStrict = (reserved ? reserved + " " : "") + reservedWords.strict;
  if (this.reservedWordsStrict = wordsRegexp(reservedStrict), this.reservedWordsStrictBind = wordsRegexp(reservedStrict + " " + reservedWords.strictBind), this.input = String(input), this.containsEsc = !1, this.pos = startPos || 0, this.curLine = 1, options.startLocation)
    this.lineStart = this.pos - options.startLocation.column, this.curLine = options.startLocation.line;
  else if (startPos) {
    if (this.lineStart = this.input.lastIndexOf(`
`, startPos - 1) + 1, this.options.locations)
      this.curLine = this.input.slice(0, this.lineStart).split(lineBreak).length;
  } else
    this.lineStart = 0;
  if (this.type = types$1.eof, this.value = null, this.start = this.end = this.pos, this.startLoc = this.endLoc = this.curPosition(), this.lastTokEndLoc = this.lastTokStartLoc = null, this.lastTokStart = this.lastTokEnd = this.pos, this.context = this.initialContext(), this.exprAllowed = !0, this.inModule = options.sourceType === "module", this.strict = this.inModule || options.strict === !0 || this.strictDirective(this.pos), this.potentialArrowAt = -1, this.potentialArrowInForAwait = !1, this.statementStart = -1, this.yieldPos = this.awaitPos = this.awaitIdentPos = 0, this.labels = [], this.undefinedExports = Object.create(null), this.pos === 0 && options.allowHashBang && this.input.slice(0, 2) === "#!")
    this.skipLineComment(2);
  this.scopeStack = [], this.enterScope(this.options.sourceType === "commonjs" ? SCOPE_FUNCTION : SCOPE_TOP), this.regexpState = null, this.privateNameStack = [];
}, prototypeAccessors = { inFunction: { configurable: !0 }, inGenerator: { configurable: !0 }, inAsync: { configurable: !0 }, canAwait: { configurable: !0 }, allowReturn: { configurable: !0 }, allowSuper: { configurable: !0 }, allowDirectSuper: { configurable: !0 }, treatFunctionsAsVar: { configurable: !0 }, allowNewDotTarget: { configurable: !0 }, allowUsing: { configurable: !0 }, inClassStaticBlock: { configurable: !0 } };
Parser.prototype.parse = function() {
  var this$1$1 = this, node = this.options.program || this.startNode();
  return this.nextToken(), this.catchStackOverflow(function() {
    return this$1$1.parseTopLevel(node);
  });
};
prototypeAccessors.inFunction.get = function() {
  return (this.currentVarScope().flags & SCOPE_FUNCTION) > 0;
};
prototypeAccessors.inGenerator.get = function() {
  return (this.currentVarScope().flags & SCOPE_GENERATOR) > 0;
};
prototypeAccessors.inAsync.get = function() {
  return (this.currentVarScope().flags & SCOPE_ASYNC) > 0;
};
prototypeAccessors.canAwait.get = function() {
  for (var i = this.scopeStack.length - 1;i >= 0; i--) {
    var ref = this.scopeStack[i], flags = ref.flags;
    if (flags & (SCOPE_CLASS_STATIC_BLOCK | SCOPE_CLASS_FIELD_INIT))
      return !1;
    if (flags & SCOPE_FUNCTION)
      return (flags & SCOPE_ASYNC) > 0;
  }
  return this.inModule && this.options.ecmaVersion >= 13 || this.options.allowAwaitOutsideFunction;
};
prototypeAccessors.allowReturn.get = function() {
  if (this.inFunction)
    return !0;
  if (this.options.allowReturnOutsideFunction && this.currentVarScope().flags & SCOPE_TOP)
    return !0;
  return !1;
};
prototypeAccessors.allowSuper.get = function() {
  var ref = this.currentThisScope(), flags = ref.flags;
  return (flags & SCOPE_SUPER) > 0 || this.options.allowSuperOutsideMethod;
};
prototypeAccessors.allowDirectSuper.get = function() {
  return (this.currentThisScope().flags & SCOPE_DIRECT_SUPER) > 0;
};
prototypeAccessors.treatFunctionsAsVar.get = function() {
  return this.treatFunctionsAsVarInScope(this.currentScope());
};
prototypeAccessors.allowNewDotTarget.get = function() {
  for (var i = this.scopeStack.length - 1;i >= 0; i--) {
    var ref = this.scopeStack[i], flags = ref.flags;
    if (flags & (SCOPE_CLASS_STATIC_BLOCK | SCOPE_CLASS_FIELD_INIT) || flags & SCOPE_FUNCTION && !(flags & SCOPE_ARROW))
      return !0;
  }
  return !1;
};
prototypeAccessors.allowUsing.get = function() {
  var ref = this.currentScope(), flags = ref.flags;
  if (flags & SCOPE_SWITCH)
    return !1;
  if (!this.inModule && flags & SCOPE_TOP)
    return !1;
  return !0;
};
prototypeAccessors.inClassStaticBlock.get = function() {
  return (this.currentVarScope().flags & SCOPE_CLASS_STATIC_BLOCK) > 0;
};
Parser.extend = function() {
  var plugins = [], len = arguments.length;
  while (len--)
    plugins[len] = arguments[len];
  var cls = this;
  for (var i = 0;i < plugins.length; i++)
    cls = plugins[i](cls);
  return cls;
};
Parser.parse = function(input, options) {
  return new this(options, input).parse();
};
Parser.parseExpressionAt = function(input, pos, options) {
  var parser = new this(options, input, pos);
  return parser.nextToken(), parser.parseExpression();
};
Parser.tokenizer = function(input, options) {
  return new this(options, input);
};
Object.defineProperties(Parser.prototype, prototypeAccessors);
var pp$9 = Parser.prototype, literal = /^(?:'((?:\\[^]|[^'\\])*?)'|"((?:\\[^]|[^"\\])*?)")/;
pp$9.strictDirective = function(start) {
  if (this.options.ecmaVersion < 5)
    return !1;
  var skip = whitespaceRE(this.inModule);
  for (;; ) {
    skip.lastIndex = start, start += skip.exec(this.input)[0].length;
    var match = literal.exec(this.input.slice(start));
    if (!match)
      return !1;
    if ((match[1] || match[2]) === "use strict") {
      skip.lastIndex = start + match[0].length;
      var spaceAfter = skip.exec(this.input), end = spaceAfter.index + spaceAfter[0].length, next = this.input.charAt(end);
      return end === this.input.length || next === ";" || next === "}" || lineBreak.test(spaceAfter[0]) && !(/[(`.[/*%<>=,?^&]/.test(next) || (next === "+" || next === "-") && this.input.charAt(end + 1) !== next || next === "!" && this.input.charAt(end + 1) === "=" || next === "i" && keywordOpAt(this, end));
    }
    if (start += match[0].length, skip.lastIndex = start, start += skip.exec(this.input)[0].length, this.input[start] === ";")
      start++;
  }
};
function keywordOpAt(parser, pos) {
  var end = pos + 1, stop = Math.min(parser.input.length, pos + 11);
  while (end < stop) {
    var ch = parser.fullCharCodeAt(end);
    if (!isIdentifierChar(ch, !0))
      break;
    end += ch <= 65535 ? 1 : 2;
  }
  if (parser.input.charCodeAt(end) === 92)
    return !1;
  return end === pos + 2 && parser.input.slice(pos, end) === "in" || end === pos + 10 && parser.input.slice(pos, end) === "instanceof";
}
pp$9.eat = function(type) {
  if (this.type === type)
    return this.next(), !0;
  else
    return !1;
};
pp$9.isContextual = function(name) {
  return this.type === types$1.name && this.value === name && !this.containsEsc;
};
pp$9.eatContextual = function(name) {
  if (!this.isContextual(name))
    return !1;
  return this.next(), !0;
};
pp$9.catchStackOverflow = function(f) {
  try {
    return f();
  } catch (e) {
    if (e instanceof Error && (/\bstack\b.*\b(exceeded|overflow)\b/i.test(e.message) || /\btoo much recursion\b/i.test(e.message)))
      this.raise(this.start, "Not enough stack space to parse input");
    else
      throw e;
  }
};
pp$9.expectContextual = function(name) {
  if (!this.eatContextual(name))
    this.unexpected();
};
pp$9.canInsertSemicolon = function() {
  return this.type === types$1.eof || this.type === types$1.braceR || lineBreak.test(this.input.slice(this.lastTokEnd, this.start));
};
pp$9.insertSemicolon = function() {
  if (this.canInsertSemicolon()) {
    if (this.options.onInsertedSemicolon)
      this.options.onInsertedSemicolon(this.lastTokEnd, this.lastTokEndLoc);
    return !0;
  }
};
pp$9.semicolon = function() {
  if (!this.eat(types$1.semi) && !this.insertSemicolon())
    this.unexpected();
};
pp$9.afterTrailingComma = function(tokType, notNext) {
  if (this.type === tokType) {
    if (this.options.onTrailingComma)
      this.options.onTrailingComma(this.lastTokStart, this.lastTokStartLoc);
    if (!notNext)
      this.next();
    return !0;
  }
};
pp$9.expect = function(type) {
  this.eat(type) || this.unexpected();
};
pp$9.unexpected = function(pos) {
  this.raise(pos != null ? pos : this.start, "Unexpected token");
};
var DestructuringErrors = function() {
  this.shorthandAssign = this.trailingComma = this.parenthesizedAssign = this.parenthesizedBind = this.doubleProto = -1;
};
pp$9.checkPatternErrors = function(refDestructuringErrors, isAssign) {
  if (!refDestructuringErrors)
    return;
  if (refDestructuringErrors.trailingComma > -1)
    this.raiseRecoverable(refDestructuringErrors.trailingComma, "Comma is not permitted after the rest element");
  var parens = isAssign ? refDestructuringErrors.parenthesizedAssign : refDestructuringErrors.parenthesizedBind;
  if (parens > -1)
    this.raiseRecoverable(parens, isAssign ? "Assigning to rvalue" : "Parenthesized pattern");
};
pp$9.checkExpressionErrors = function(refDestructuringErrors, andThrow) {
  if (!refDestructuringErrors)
    return !1;
  var { shorthandAssign, doubleProto } = refDestructuringErrors;
  if (!andThrow)
    return shorthandAssign >= 0 || doubleProto >= 0;
  if (shorthandAssign >= 0)
    this.raise(shorthandAssign, "Shorthand property assignments are valid only in destructuring patterns");
  if (doubleProto >= 0)
    this.raiseRecoverable(doubleProto, "Redefinition of __proto__ property");
};
pp$9.checkYieldAwaitInDefaultParams = function() {
  if (this.yieldPos && (!this.awaitPos || this.yieldPos < this.awaitPos))
    this.raise(this.yieldPos, "Yield expression cannot be a default value");
  if (this.awaitPos)
    this.raise(this.awaitPos, "Await expression cannot be a default value");
};
pp$9.isSimpleAssignTarget = function(expr) {
  if (expr.type === "ParenthesizedExpression")
    return this.isSimpleAssignTarget(expr.expression);
  return expr.type === "Identifier" || expr.type === "MemberExpression";
};
var pp$8 = Parser.prototype;
pp$8.parseTopLevel = function(node) {
  var exports$1 = Object.create(null);
  if (!node.body)
    node.body = [];
  while (this.type !== types$1.eof) {
    var stmt = this.parseStatement(null, !0, exports$1);
    node.body.push(stmt);
  }
  if (this.inModule)
    for (var i = 0, list = Object.keys(this.undefinedExports);i < list.length; i += 1) {
      var name = list[i];
      this.raiseRecoverable(this.undefinedExports[name].start, "Export '" + name + "' is not defined");
    }
  return this.adaptDirectivePrologue(node.body), this.next(), node.sourceType = this.options.sourceType === "commonjs" ? "script" : this.options.sourceType, this.finishNode(node, "Program");
};
var loopLabel = { kind: "loop" }, switchLabel = { kind: "switch" };
pp$8.isLet = function(context) {
  if (this.options.ecmaVersion < 6 || !this.isContextual("let"))
    return !1;
  var skipRE = whitespaceRE(this.inModule);
  skipRE.lastIndex = this.pos;
  var skip = skipRE.exec(this.input), next = this.pos + skip[0].length, nextCh = this.fullCharCodeAt(next);
  if (nextCh === 91 || nextCh === 92)
    return !0;
  if (context)
    return !1;
  if (nextCh === 123)
    return !0;
  if (isIdentifierStart(nextCh)) {
    var start = next;
    do
      next += nextCh <= 65535 ? 1 : 2;
    while (isIdentifierChar(nextCh = this.fullCharCodeAt(next)));
    if (nextCh === 92)
      return !0;
    var ident = this.input.slice(start, next);
    if (!keywordRelationalOperator.test(ident))
      return !0;
  }
  return !1;
};
pp$8.isAsyncFunction = function() {
  if (this.options.ecmaVersion < 8 || !this.isContextual("async"))
    return !1;
  var skipRE = whitespaceRE(this.inModule);
  skipRE.lastIndex = this.pos;
  var skip = skipRE.exec(this.input), next = this.pos + skip[0].length, after;
  return !lineBreak.test(this.input.slice(this.pos, next)) && this.input.slice(next, next + 8) === "function" && (next + 8 === this.input.length || !(isIdentifierChar(after = this.fullCharCodeAt(next + 8)) || after === 92));
};
pp$8.isUsingKeyword = function(isAwaitUsing, isFor) {
  if (this.options.ecmaVersion < 17 || !this.isContextual(isAwaitUsing ? "await" : "using"))
    return !1;
  var skipRE = whitespaceRE(this.inModule);
  skipRE.lastIndex = this.pos;
  var skip = skipRE.exec(this.input), next = this.pos + skip[0].length;
  if (lineBreak.test(this.input.slice(this.pos, next)))
    return !1;
  if (isAwaitUsing) {
    var usingEndPos = next + 5, after;
    if (this.input.slice(next, usingEndPos) !== "using" || usingEndPos === this.input.length || isIdentifierChar(after = this.fullCharCodeAt(usingEndPos)) || after === 92)
      return !1;
    skipRE.lastIndex = usingEndPos;
    var skipAfterUsing = skipRE.exec(this.input);
    if (next = usingEndPos + skipAfterUsing[0].length, skipAfterUsing && lineBreak.test(this.input.slice(usingEndPos, next)))
      return !1;
  }
  var ch = this.fullCharCodeAt(next);
  if (!isIdentifierStart(ch) && ch !== 92)
    return !1;
  var idStart = next;
  do
    next += ch <= 65535 ? 1 : 2;
  while (isIdentifierChar(ch = this.fullCharCodeAt(next)));
  if (ch === 92)
    return !0;
  var id = this.input.slice(idStart, next);
  if (keywordRelationalOperator.test(id))
    return !1;
  if (isFor && !isAwaitUsing && id === "of") {
    skipRE.lastIndex = next;
    var skipAfterOf = skipRE.exec(this.input);
    if (next = next + skipAfterOf[0].length, this.input.charCodeAt(next) !== 61 || (ch = this.input.charCodeAt(next + 1)) === 61 || ch === 62)
      return !1;
  }
  return !0;
};
pp$8.isAwaitUsing = function(isFor) {
  return this.isUsingKeyword(!0, isFor);
};
pp$8.isUsing = function(isFor) {
  return this.isUsingKeyword(!1, isFor);
};
pp$8.parseStatement = function(context, topLevel, exports$1) {
  var starttype = this.type, node = this.startNode(), kind;
  if (this.statementStart = this.start, this.isLet(context))
    starttype = types$1._var, kind = "let";
  switch (starttype) {
    case types$1._break:
    case types$1._continue:
      return this.parseBreakContinueStatement(node, starttype.keyword);
    case types$1._debugger:
      return this.parseDebuggerStatement(node);
    case types$1._do:
      return this.parseDoStatement(node);
    case types$1._for:
      return this.parseForStatement(node);
    case types$1._function:
      if (context && (this.strict || context !== "if" && context !== "label") && this.options.ecmaVersion >= 6)
        this.unexpected();
      return this.parseFunctionStatement(node, !1, !context);
    case types$1._class:
      if (context)
        this.unexpected();
      return this.parseClass(node, !0);
    case types$1._if:
      return this.parseIfStatement(node);
    case types$1._return:
      return this.parseReturnStatement(node);
    case types$1._switch:
      return this.parseSwitchStatement(node);
    case types$1._throw:
      return this.parseThrowStatement(node);
    case types$1._try:
      return this.parseTryStatement(node);
    case types$1._const:
    case types$1._var:
      if (kind = kind || this.value, context && kind !== "var")
        this.unexpected();
      return this.parseVarStatement(node, kind);
    case types$1._while:
      return this.parseWhileStatement(node);
    case types$1._with:
      return this.parseWithStatement(node);
    case types$1.braceL:
      return this.parseBlock(!0, node);
    case types$1.semi:
      return this.parseEmptyStatement(node);
    case types$1._export:
    case types$1._import:
      if (this.options.ecmaVersion > 10 && starttype === types$1._import) {
        var skipRE = whitespaceRE(this.inModule);
        skipRE.lastIndex = this.pos;
        var skip = skipRE.exec(this.input), next = this.pos + skip[0].length, nextCh = this.input.charCodeAt(next);
        if (nextCh === 40 || nextCh === 46)
          return this.parseExpressionStatement(node, this.parseExpression());
      }
      if (!this.options.allowImportExportEverywhere) {
        if (!topLevel)
          this.raise(this.start, "'import' and 'export' may only appear at the top level");
        if (!this.inModule)
          this.raise(this.start, "'import' and 'export' may appear only with 'sourceType: module'");
      }
      return starttype === types$1._import ? this.parseImport(node) : this.parseExport(node, exports$1);
    default:
      if (this.isAsyncFunction()) {
        if (context)
          this.unexpected();
        return this.next(), this.parseFunctionStatement(node, !0, !context);
      }
      var usingKind = this.isAwaitUsing(!1) ? "await using" : this.isUsing(!1) ? "using" : null;
      if (usingKind) {
        if (!this.allowUsing)
          this.raise(this.start, "Using declaration cannot appear in the top level when source type is `script` or in the bare case statement");
        if (context)
          this.raise(this.start, "Using declaration is not allowed in single-statement positions");
        if (usingKind === "await using") {
          if (!this.canAwait)
            this.raise(this.start, "Await using cannot appear outside of async function");
          this.next();
        }
        return this.next(), this.parseVar(node, !1, usingKind), this.semicolon(), this.finishNode(node, "VariableDeclaration");
      }
      var maybeName = this.value, expr = this.parseExpression();
      if (starttype === types$1.name && expr.type === "Identifier" && this.eat(types$1.colon))
        return this.parseLabeledStatement(node, maybeName, expr, context);
      else
        return this.parseExpressionStatement(node, expr);
  }
};
pp$8.parseBreakContinueStatement = function(node, keyword) {
  var isBreak = keyword === "break";
  if (this.next(), this.eat(types$1.semi) || this.insertSemicolon())
    node.label = null;
  else if (this.type !== types$1.name)
    this.unexpected();
  else
    node.label = this.parseIdent(!0), this.semicolon();
  var i = 0;
  for (;i < this.labels.length; ++i) {
    var lab = this.labels[i];
    if (node.label == null || lab.name === node.label.name) {
      if (lab.kind != null && (isBreak || lab.kind === "loop"))
        break;
      if (node.label && isBreak)
        break;
    }
  }
  if (i === this.labels.length)
    this.raise(node.start, "Unsyntactic " + keyword);
  return this.finishNode(node, isBreak ? "BreakStatement" : "ContinueStatement");
};
pp$8.parseDebuggerStatement = function(node) {
  return this.next(), this.semicolon(), this.finishNode(node, "DebuggerStatement");
};
pp$8.parseDoStatement = function(node) {
  if (this.next(), this.labels.push(loopLabel), node.body = this.parseStatement("do"), this.labels.pop(), this.expect(types$1._while), node.test = this.parseParenExpression(), this.options.ecmaVersion >= 6)
    this.eat(types$1.semi);
  else
    this.semicolon();
  return this.finishNode(node, "DoWhileStatement");
};
pp$8.parseForStatement = function(node) {
  this.next();
  var awaitAt = this.options.ecmaVersion >= 9 && this.canAwait && this.eatContextual("await") ? this.lastTokStart : -1;
  if (this.labels.push(loopLabel), this.enterScope(0), this.expect(types$1.parenL), this.type === types$1.semi) {
    if (awaitAt > -1)
      this.unexpected(awaitAt);
    return this.parseFor(node, null);
  }
  var isLet = this.isLet();
  if (this.type === types$1._var || this.type === types$1._const || isLet) {
    var init$1 = this.startNode(), kind = isLet ? "let" : this.value;
    return this.next(), this.parseVar(init$1, !0, kind), this.finishNode(init$1, "VariableDeclaration"), this.parseForAfterInit(node, init$1, awaitAt);
  }
  var startsWithLet = this.isContextual("let"), isForOf = !1, usingKind = this.isUsing(!0) ? "using" : this.isAwaitUsing(!0) ? "await using" : null;
  if (usingKind) {
    var init$2 = this.startNode();
    if (this.next(), usingKind === "await using") {
      if (!this.canAwait)
        this.raise(this.start, "Await using cannot appear outside of async function");
      this.next();
    }
    return this.parseVar(init$2, !0, usingKind), this.finishNode(init$2, "VariableDeclaration"), this.parseForAfterInit(node, init$2, awaitAt);
  }
  var containsEsc = this.containsEsc, refDestructuringErrors = new DestructuringErrors, initPos = this.start, init = awaitAt > -1 ? this.parseExprSubscripts(refDestructuringErrors, "await") : this.parseExpression(!0, refDestructuringErrors);
  if (this.type === types$1._in || (isForOf = this.options.ecmaVersion >= 6 && this.isContextual("of"))) {
    if (awaitAt > -1) {
      if (this.type === types$1._in)
        this.unexpected(awaitAt);
      node.await = !0;
    } else if (isForOf && this.options.ecmaVersion >= 8) {
      if (init.start === initPos && !containsEsc && init.type === "Identifier" && init.name === "async")
        this.unexpected();
      else if (this.options.ecmaVersion >= 9)
        node.await = !1;
    }
    if (startsWithLet && isForOf)
      this.raise(init.start, "The left-hand side of a for-of loop may not start with 'let'.");
    return this.toAssignable(init, !1, refDestructuringErrors), this.checkLValPattern(init), this.parseForIn(node, init);
  } else
    this.checkExpressionErrors(refDestructuringErrors, !0);
  if (awaitAt > -1)
    this.unexpected(awaitAt);
  return this.parseFor(node, init);
};
pp$8.parseForAfterInit = function(node, init, awaitAt) {
  if ((this.type === types$1._in || this.options.ecmaVersion >= 6 && this.isContextual("of")) && init.declarations.length === 1) {
    if (this.type === types$1._in) {
      if ((init.kind === "using" || init.kind === "await using") && !init.declarations[0].init)
        this.raise(this.start, "Using declaration is not allowed in for-in loops");
      if (this.options.ecmaVersion >= 9 && awaitAt > -1)
        this.unexpected(awaitAt);
    } else if (this.options.ecmaVersion >= 9)
      node.await = awaitAt > -1;
    return this.parseForIn(node, init);
  }
  if (awaitAt > -1)
    this.unexpected(awaitAt);
  return this.parseFor(node, init);
};
pp$8.parseFunctionStatement = function(node, isAsync, declarationPosition) {
  return this.next(), this.parseFunction(node, FUNC_STATEMENT | (declarationPosition ? 0 : FUNC_HANGING_STATEMENT), !1, isAsync);
};
pp$8.parseIfStatement = function(node) {
  return this.next(), node.test = this.parseParenExpression(), node.consequent = this.parseStatement("if"), node.alternate = this.eat(types$1._else) ? this.parseStatement("if") : null, this.finishNode(node, "IfStatement");
};
pp$8.parseReturnStatement = function(node) {
  if (!this.allowReturn)
    this.raise(this.start, "'return' outside of function");
  if (this.next(), this.eat(types$1.semi) || this.insertSemicolon())
    node.argument = null;
  else
    node.argument = this.parseExpression(), this.semicolon();
  return this.finishNode(node, "ReturnStatement");
};
pp$8.parseSwitchStatement = function(node) {
  this.next(), node.discriminant = this.parseParenExpression(), node.cases = [], this.expect(types$1.braceL), this.labels.push(switchLabel), this.enterScope(SCOPE_SWITCH);
  var cur;
  for (var sawDefault = !1;this.type !== types$1.braceR; )
    if (this.type === types$1._case || this.type === types$1._default) {
      var isCase = this.type === types$1._case;
      if (cur)
        this.finishNode(cur, "SwitchCase");
      if (node.cases.push(cur = this.startNode()), cur.consequent = [], this.next(), isCase)
        cur.test = this.parseExpression();
      else {
        if (sawDefault)
          this.raiseRecoverable(this.lastTokStart, "Multiple default clauses");
        sawDefault = !0, cur.test = null;
      }
      this.expect(types$1.colon);
    } else {
      if (!cur)
        this.unexpected();
      cur.consequent.push(this.parseStatement(null));
    }
  if (this.exitScope(), cur)
    this.finishNode(cur, "SwitchCase");
  return this.next(), this.labels.pop(), this.finishNode(node, "SwitchStatement");
};
pp$8.parseThrowStatement = function(node) {
  if (this.next(), lineBreak.test(this.input.slice(this.lastTokEnd, this.start)))
    this.raise(this.lastTokEnd, "Illegal newline after throw");
  return node.argument = this.parseExpression(), this.semicolon(), this.finishNode(node, "ThrowStatement");
};
var empty$1 = [];
pp$8.parseCatchClauseParam = function() {
  var param = this.parseBindingAtom(), simple = param.type === "Identifier";
  return this.enterScope(simple ? SCOPE_SIMPLE_CATCH : 0), this.checkLValPattern(param, simple ? BIND_SIMPLE_CATCH : BIND_LEXICAL), this.expect(types$1.parenR), param;
};
pp$8.parseTryStatement = function(node) {
  if (this.next(), node.block = this.parseBlock(), node.handler = null, this.type === types$1._catch) {
    var clause = this.startNode();
    if (this.next(), this.eat(types$1.parenL))
      clause.param = this.parseCatchClauseParam();
    else {
      if (this.options.ecmaVersion < 10)
        this.unexpected();
      clause.param = null, this.enterScope(0);
    }
    clause.body = this.parseBlock(!1), this.exitScope(), node.handler = this.finishNode(clause, "CatchClause");
  }
  if (node.finalizer = this.eat(types$1._finally) ? this.parseBlock() : null, !node.handler && !node.finalizer)
    this.raise(node.start, "Missing catch or finally clause");
  return this.finishNode(node, "TryStatement");
};
pp$8.parseVarStatement = function(node, kind, allowMissingInitializer) {
  return this.next(), this.parseVar(node, !1, kind, allowMissingInitializer), this.semicolon(), this.finishNode(node, "VariableDeclaration");
};
pp$8.parseWhileStatement = function(node) {
  return this.next(), node.test = this.parseParenExpression(), this.labels.push(loopLabel), node.body = this.parseStatement("while"), this.labels.pop(), this.finishNode(node, "WhileStatement");
};
pp$8.parseWithStatement = function(node) {
  if (this.strict)
    this.raise(this.start, "'with' in strict mode");
  return this.next(), node.object = this.parseParenExpression(), node.body = this.parseStatement("with"), this.finishNode(node, "WithStatement");
};
pp$8.parseEmptyStatement = function(node) {
  return this.next(), this.finishNode(node, "EmptyStatement");
};
pp$8.parseLabeledStatement = function(node, maybeName, expr, context) {
  for (var i$1 = 0, list = this.labels;i$1 < list.length; i$1 += 1) {
    var label = list[i$1];
    if (label.name === maybeName)
      this.raise(expr.start, "Label '" + maybeName + "' is already declared");
  }
  var kind = this.type.isLoop ? "loop" : this.type === types$1._switch ? "switch" : null;
  for (var i = this.labels.length - 1;i >= 0; i--) {
    var label$1 = this.labels[i];
    if (label$1.statementStart === node.start)
      label$1.statementStart = this.start, label$1.kind = kind;
    else
      break;
  }
  return this.labels.push({ name: maybeName, kind, statementStart: this.start }), node.body = this.parseStatement(context ? context.indexOf("label") === -1 ? context + "label" : context : "label"), this.labels.pop(), node.label = expr, this.finishNode(node, "LabeledStatement");
};
pp$8.parseExpressionStatement = function(node, expr) {
  return node.expression = expr, this.semicolon(), this.finishNode(node, "ExpressionStatement");
};
pp$8.parseBlock = function(createNewLexicalScope, node, exitStrict) {
  if (createNewLexicalScope === void 0)
    createNewLexicalScope = !0;
  if (node === void 0)
    node = this.startNode();
  if (node.body = [], this.expect(types$1.braceL), createNewLexicalScope)
    this.enterScope(0);
  while (this.type !== types$1.braceR) {
    var stmt = this.parseStatement(null);
    node.body.push(stmt);
  }
  if (exitStrict)
    this.strict = !1;
  if (this.next(), createNewLexicalScope)
    this.exitScope();
  return this.finishNode(node, "BlockStatement");
};
pp$8.parseFor = function(node, init) {
  return node.init = init, this.expect(types$1.semi), node.test = this.type === types$1.semi ? null : this.parseExpression(), this.expect(types$1.semi), node.update = this.type === types$1.parenR ? null : this.parseExpression(), this.expect(types$1.parenR), node.body = this.parseStatement("for"), this.exitScope(), this.labels.pop(), this.finishNode(node, "ForStatement");
};
pp$8.parseForIn = function(node, init) {
  var isForIn = this.type === types$1._in;
  if (this.next(), init.type === "VariableDeclaration" && init.declarations[0].init != null && (!isForIn || this.options.ecmaVersion < 8 || this.strict || init.kind !== "var" || init.declarations[0].id.type !== "Identifier"))
    this.raise(init.start, (isForIn ? "for-in" : "for-of") + " loop variable declaration may not have an initializer");
  return node.left = init, node.right = isForIn ? this.parseExpression() : this.parseMaybeAssign(), this.expect(types$1.parenR), node.body = this.parseStatement("for"), this.exitScope(), this.labels.pop(), this.finishNode(node, isForIn ? "ForInStatement" : "ForOfStatement");
};
pp$8.parseVar = function(node, isFor, kind, allowMissingInitializer) {
  node.declarations = [], node.kind = kind;
  for (;; ) {
    var decl = this.startNode();
    if (this.parseVarId(decl, kind), this.eat(types$1.eq))
      decl.init = this.parseMaybeAssign(isFor);
    else if (!allowMissingInitializer && (kind === "const" || kind === "using" || kind === "await using" || decl.id.type !== "Identifier") && !(isFor && (this.type === types$1._in || this.options.ecmaVersion >= 6 && this.isContextual("of"))))
      this.raise(this.lastTokEnd, decl.id.type !== "Identifier" ? "Complex binding patterns require an initialization value" : "Missing initializer in " + kind + " declaration");
    else
      decl.init = null;
    if (node.declarations.push(this.finishNode(decl, "VariableDeclarator")), !this.eat(types$1.comma))
      break;
  }
  return node;
};
pp$8.parseVarId = function(decl, kind) {
  decl.id = kind === "using" || kind === "await using" ? this.parseIdent() : this.parseBindingAtom(), this.checkLValPattern(decl.id, kind === "var" ? BIND_VAR : BIND_LEXICAL, !1);
};
var FUNC_STATEMENT = 1, FUNC_HANGING_STATEMENT = 2, FUNC_NULLABLE_ID = 4;
pp$8.parseFunction = function(node, statement, allowExpressionBody, isAsync, forInit) {
  if (this.initFunction(node), this.options.ecmaVersion >= 9 || this.options.ecmaVersion >= 6 && !isAsync) {
    if (this.type === types$1.star && statement & FUNC_HANGING_STATEMENT)
      this.unexpected();
    node.generator = this.eat(types$1.star);
  }
  if (this.options.ecmaVersion >= 8)
    node.async = !!isAsync;
  if (statement & FUNC_STATEMENT) {
    if (node.id = statement & FUNC_NULLABLE_ID && this.type !== types$1.name ? null : this.parseIdent(), node.id && !(statement & FUNC_HANGING_STATEMENT))
      this.checkLValSimple(node.id, this.strict || node.generator || node.async ? this.treatFunctionsAsVar ? BIND_VAR : BIND_LEXICAL : BIND_FUNCTION);
  }
  var oldYieldPos = this.yieldPos, oldAwaitPos = this.awaitPos, oldAwaitIdentPos = this.awaitIdentPos;
  if (this.yieldPos = 0, this.awaitPos = 0, this.awaitIdentPos = 0, this.enterScope(functionFlags(node.async, node.generator)), !(statement & FUNC_STATEMENT))
    node.id = this.type === types$1.name ? this.parseIdent() : null;
  return this.parseFunctionParams(node), this.parseFunctionBody(node, allowExpressionBody, !1, forInit), this.yieldPos = oldYieldPos, this.awaitPos = oldAwaitPos, this.awaitIdentPos = oldAwaitIdentPos, this.finishNode(node, statement & FUNC_STATEMENT ? "FunctionDeclaration" : "FunctionExpression");
};
pp$8.parseFunctionParams = function(node) {
  this.expect(types$1.parenL), node.params = this.parseBindingList(types$1.parenR, !1, this.options.ecmaVersion >= 8), this.checkYieldAwaitInDefaultParams();
};
pp$8.parseClass = function(node, isStatement) {
  this.next();
  var oldStrict = this.strict;
  this.strict = !0, this.parseClassId(node, isStatement), this.parseClassSuper(node);
  var privateNameMap = this.enterClassBody(), classBody = this.startNode(), hadConstructor = !1;
  classBody.body = [], this.expect(types$1.braceL);
  while (this.type !== types$1.braceR) {
    var element = this.parseClassElement(node.superClass !== null);
    if (element) {
      if (classBody.body.push(element), element.type === "MethodDefinition" && element.kind === "constructor") {
        if (hadConstructor)
          this.raiseRecoverable(element.start, "Duplicate constructor in the same class");
        hadConstructor = !0;
      } else if (element.key && element.key.type === "PrivateIdentifier" && isPrivateNameConflicted(privateNameMap, element))
        this.raiseRecoverable(element.key.start, "Identifier '#" + element.key.name + "' has already been declared");
    }
  }
  return this.strict = oldStrict, this.next(), node.body = this.finishNode(classBody, "ClassBody"), this.exitClassBody(), this.finishNode(node, isStatement ? "ClassDeclaration" : "ClassExpression");
};
pp$8.parseClassElement = function(constructorAllowsSuper) {
  if (this.eat(types$1.semi))
    return null;
  var ecmaVersion = this.options.ecmaVersion, node = this.startNode(), keyName = "", isGenerator = !1, isAsync = !1, kind = "method", isStatic = !1;
  if (this.eatContextual("static")) {
    if (ecmaVersion >= 13 && this.eat(types$1.braceL))
      return this.parseClassStaticBlock(node), node;
    if (this.isClassElementNameStart() || this.type === types$1.star)
      isStatic = !0;
    else
      keyName = "static";
  }
  if (node.static = isStatic, !keyName && ecmaVersion >= 8 && this.eatContextual("async"))
    if ((this.isClassElementNameStart() || this.type === types$1.star) && !this.canInsertSemicolon())
      isAsync = !0;
    else
      keyName = "async";
  if (!keyName && (ecmaVersion >= 9 || !isAsync) && this.eat(types$1.star))
    isGenerator = !0;
  if (!keyName && !isAsync && !isGenerator) {
    var lastValue = this.value;
    if (this.eatContextual("get") || this.eatContextual("set"))
      if (this.isClassElementNameStart())
        kind = lastValue;
      else
        keyName = lastValue;
  }
  if (keyName)
    node.computed = !1, node.key = this.startNodeAt(this.lastTokStart, this.lastTokStartLoc), node.key.name = keyName, this.finishNode(node.key, "Identifier");
  else
    this.parseClassElementName(node);
  if (ecmaVersion < 13 || this.type === types$1.parenL || kind !== "method" || isGenerator || isAsync) {
    var isConstructor = !node.static && checkKeyName(node, "constructor"), allowsDirectSuper = isConstructor && constructorAllowsSuper;
    if (isConstructor && kind !== "method")
      this.raise(node.key.start, "Constructor can't have get/set modifier");
    node.kind = isConstructor ? "constructor" : kind, this.parseClassMethod(node, isGenerator, isAsync, allowsDirectSuper);
  } else
    this.parseClassField(node);
  return node;
};
pp$8.isClassElementNameStart = function() {
  return this.type === types$1.name || this.type === types$1.privateId || this.type === types$1.num || this.type === types$1.string || this.type === types$1.bracketL || this.type.keyword;
};
pp$8.parseClassElementName = function(element) {
  if (this.type === types$1.privateId) {
    if (this.value === "constructor")
      this.raise(this.start, "Classes can't have an element named '#constructor'");
    element.computed = !1, element.key = this.parsePrivateIdent();
  } else
    this.parsePropertyName(element);
};
pp$8.parseClassMethod = function(method, isGenerator, isAsync, allowsDirectSuper) {
  var key = method.key;
  if (method.kind === "constructor") {
    if (isGenerator)
      this.raise(key.start, "Constructor can't be a generator");
    if (isAsync)
      this.raise(key.start, "Constructor can't be an async method");
  } else if (method.static && checkKeyName(method, "prototype"))
    this.raise(key.start, "Classes may not have a static property named prototype");
  var value = method.value = this.parseMethod(isGenerator, isAsync, allowsDirectSuper);
  if (method.kind === "get" && value.params.length !== 0)
    this.raiseRecoverable(value.start, "getter should have no params");
  if (method.kind === "set" && value.params.length !== 1)
    this.raiseRecoverable(value.start, "setter should have exactly one param");
  if (method.kind === "set" && value.params[0].type === "RestElement")
    this.raiseRecoverable(value.params[0].start, "Setter cannot use rest params");
  return this.finishNode(method, "MethodDefinition");
};
pp$8.parseClassField = function(field) {
  if (checkKeyName(field, "constructor"))
    this.raise(field.key.start, "Classes can't have a field named 'constructor'");
  else if (field.static && checkKeyName(field, "prototype"))
    this.raise(field.key.start, "Classes can't have a static field named 'prototype'");
  if (this.eat(types$1.eq))
    this.enterScope(SCOPE_CLASS_FIELD_INIT | SCOPE_SUPER), field.value = this.parseMaybeAssign(), this.exitScope();
  else
    field.value = null;
  return this.semicolon(), this.finishNode(field, "PropertyDefinition");
};
pp$8.parseClassStaticBlock = function(node) {
  node.body = [];
  var oldLabels = this.labels;
  this.labels = [], this.enterScope(SCOPE_CLASS_STATIC_BLOCK | SCOPE_SUPER);
  while (this.type !== types$1.braceR) {
    var stmt = this.parseStatement(null);
    node.body.push(stmt);
  }
  return this.next(), this.exitScope(), this.labels = oldLabels, this.finishNode(node, "StaticBlock");
};
pp$8.parseClassId = function(node, isStatement) {
  if (this.type === types$1.name) {
    if (node.id = this.parseIdent(), isStatement)
      this.checkLValSimple(node.id, BIND_LEXICAL, !1);
    else if (this.strict && this.reservedWordsStrictBind.test(node.id.name))
      this.raiseRecoverable(node.id.start, "Binding " + node.id.name + " in strict mode");
  } else {
    if (isStatement === !0)
      this.unexpected();
    node.id = null;
  }
};
pp$8.parseClassSuper = function(node) {
  node.superClass = this.eat(types$1._extends) ? this.parseExprSubscripts(null, !1) : null;
};
pp$8.enterClassBody = function() {
  var element = { declared: Object.create(null), used: [] };
  return this.privateNameStack.push(element), element.declared;
};
pp$8.exitClassBody = function() {
  var ref = this.privateNameStack.pop(), { declared, used } = ref;
  if (!this.options.checkPrivateFields)
    return;
  var len = this.privateNameStack.length, parent = len === 0 ? null : this.privateNameStack[len - 1];
  for (var i = 0;i < used.length; ++i) {
    var id = used[i];
    if (!hasOwn(declared, id.name))
      if (parent)
        parent.used.push(id);
      else
        this.raiseRecoverable(id.start, "Private field '#" + id.name + "' must be declared in an enclosing class");
  }
};
function isPrivateNameConflicted(privateNameMap, element) {
  var name = element.key.name, curr = privateNameMap[name], next = "true";
  if (element.type === "MethodDefinition" && (element.kind === "get" || element.kind === "set"))
    next = (element.static ? "s" : "i") + element.kind;
  if (curr === "iget" && next === "iset" || curr === "iset" && next === "iget" || curr === "sget" && next === "sset" || curr === "sset" && next === "sget")
    return privateNameMap[name] = "true", !1;
  else if (!curr)
    return privateNameMap[name] = next, !1;
  else
    return !0;
}
function checkKeyName(node, name) {
  var { computed, key } = node;
  return !computed && (key.type === "Identifier" && key.name === name || key.type === "Literal" && key.value === name);
}
pp$8.parseExportAllDeclaration = function(node, exports$1) {
  if (this.options.ecmaVersion >= 11)
    if (this.eatContextual("as"))
      node.exported = this.parseModuleExportName(), this.checkExport(exports$1, node.exported, this.lastTokStart);
    else
      node.exported = null;
  if (this.expectContextual("from"), this.type !== types$1.string)
    this.unexpected();
  if (node.source = this.parseExprAtom(), this.options.ecmaVersion >= 16)
    node.attributes = this.parseWithClause();
  return this.semicolon(), this.finishNode(node, "ExportAllDeclaration");
};
pp$8.parseExport = function(node, exports$1) {
  if (this.next(), this.eat(types$1.star))
    return this.parseExportAllDeclaration(node, exports$1);
  if (this.eat(types$1._default))
    return this.checkExport(exports$1, "default", this.lastTokStart), node.declaration = this.parseExportDefaultDeclaration(), this.finishNode(node, "ExportDefaultDeclaration");
  if (this.shouldParseExportStatement()) {
    if (node.declaration = this.parseExportDeclaration(node), node.declaration.type === "VariableDeclaration")
      this.checkVariableExport(exports$1, node.declaration.declarations);
    else
      this.checkExport(exports$1, node.declaration.id, node.declaration.id.start);
    if (node.specifiers = [], node.source = null, this.options.ecmaVersion >= 16)
      node.attributes = [];
  } else {
    if (node.declaration = null, node.specifiers = this.parseExportSpecifiers(exports$1), this.eatContextual("from")) {
      if (this.type !== types$1.string)
        this.unexpected();
      if (node.source = this.parseExprAtom(), this.options.ecmaVersion >= 16)
        node.attributes = this.parseWithClause();
    } else {
      for (var i = 0, list = node.specifiers;i < list.length; i += 1) {
        var spec = list[i];
        if (this.checkUnreserved(spec.local), this.checkLocalExport(spec.local), spec.local.type === "Literal")
          this.raise(spec.local.start, "A string literal cannot be used as an exported binding without `from`.");
      }
      if (node.source = null, this.options.ecmaVersion >= 16)
        node.attributes = [];
    }
    this.semicolon();
  }
  return this.finishNode(node, "ExportNamedDeclaration");
};
pp$8.parseExportDeclaration = function(node) {
  return this.parseStatement(null);
};
pp$8.parseExportDefaultDeclaration = function() {
  var isAsync;
  if (this.type === types$1._function || (isAsync = this.isAsyncFunction())) {
    var fNode = this.startNode();
    if (this.next(), isAsync)
      this.next();
    return this.parseFunction(fNode, FUNC_STATEMENT | FUNC_NULLABLE_ID, !1, isAsync);
  } else if (this.type === types$1._class) {
    var cNode = this.startNode();
    return this.parseClass(cNode, "nullableID");
  } else {
    var declaration = this.parseMaybeAssign();
    return this.semicolon(), declaration;
  }
};
pp$8.checkExport = function(exports$1, name, pos) {
  if (!exports$1)
    return;
  if (typeof name !== "string")
    name = name.type === "Identifier" ? name.name : name.value;
  if (hasOwn(exports$1, name))
    this.raiseRecoverable(pos, "Duplicate export '" + name + "'");
  exports$1[name] = !0;
};
pp$8.checkPatternExport = function(exports$1, pat) {
  var type = pat.type;
  if (type === "Identifier")
    this.checkExport(exports$1, pat, pat.start);
  else if (type === "ObjectPattern")
    for (var i = 0, list = pat.properties;i < list.length; i += 1) {
      var prop = list[i];
      this.checkPatternExport(exports$1, prop);
    }
  else if (type === "ArrayPattern")
    for (var i$1 = 0, list$1 = pat.elements;i$1 < list$1.length; i$1 += 1) {
      var elt = list$1[i$1];
      if (elt)
        this.checkPatternExport(exports$1, elt);
    }
  else if (type === "Property")
    this.checkPatternExport(exports$1, pat.value);
  else if (type === "AssignmentPattern")
    this.checkPatternExport(exports$1, pat.left);
  else if (type === "RestElement")
    this.checkPatternExport(exports$1, pat.argument);
};
pp$8.checkVariableExport = function(exports$1, decls) {
  if (!exports$1)
    return;
  for (var i = 0, list = decls;i < list.length; i += 1) {
    var decl = list[i];
    this.checkPatternExport(exports$1, decl.id);
  }
};
pp$8.shouldParseExportStatement = function() {
  return this.type.keyword === "var" || this.type.keyword === "const" || this.type.keyword === "class" || this.type.keyword === "function" || this.isLet() || this.isAsyncFunction();
};
pp$8.parseExportSpecifier = function(exports$1) {
  var node = this.startNode();
  return node.local = this.parseModuleExportName(), node.exported = this.eatContextual("as") ? this.parseModuleExportName() : node.local, this.checkExport(exports$1, node.exported, node.exported.start), this.finishNode(node, "ExportSpecifier");
};
pp$8.parseExportSpecifiers = function(exports$1) {
  var nodes = [], first = !0;
  this.expect(types$1.braceL);
  while (!this.eat(types$1.braceR)) {
    if (!first) {
      if (this.expect(types$1.comma), this.afterTrailingComma(types$1.braceR))
        break;
    } else
      first = !1;
    nodes.push(this.parseExportSpecifier(exports$1));
  }
  return nodes;
};
pp$8.parseImport = function(node) {
  if (this.next(), this.type === types$1.string)
    node.specifiers = empty$1, node.source = this.parseExprAtom();
  else
    node.specifiers = this.parseImportSpecifiers(), this.expectContextual("from"), node.source = this.type === types$1.string ? this.parseExprAtom() : this.unexpected();
  if (this.options.ecmaVersion >= 16)
    node.attributes = this.parseWithClause();
  return this.semicolon(), this.finishNode(node, "ImportDeclaration");
};
pp$8.parseImportSpecifier = function() {
  var node = this.startNode();
  if (node.imported = this.parseModuleExportName(), this.eatContextual("as"))
    node.local = this.parseIdent();
  else
    this.checkUnreserved(node.imported), node.local = node.imported;
  return this.checkLValSimple(node.local, BIND_LEXICAL), this.finishNode(node, "ImportSpecifier");
};
pp$8.parseImportDefaultSpecifier = function() {
  var node = this.startNode();
  return node.local = this.parseIdent(), this.checkLValSimple(node.local, BIND_LEXICAL), this.finishNode(node, "ImportDefaultSpecifier");
};
pp$8.parseImportNamespaceSpecifier = function() {
  var node = this.startNode();
  return this.next(), this.expectContextual("as"), node.local = this.parseIdent(), this.checkLValSimple(node.local, BIND_LEXICAL), this.finishNode(node, "ImportNamespaceSpecifier");
};
pp$8.parseImportSpecifiers = function() {
  var nodes = [], first = !0;
  if (this.type === types$1.name) {
    if (nodes.push(this.parseImportDefaultSpecifier()), !this.eat(types$1.comma))
      return nodes;
  }
  if (this.type === types$1.star)
    return nodes.push(this.parseImportNamespaceSpecifier()), nodes;
  this.expect(types$1.braceL);
  while (!this.eat(types$1.braceR)) {
    if (!first) {
      if (this.expect(types$1.comma), this.afterTrailingComma(types$1.braceR))
        break;
    } else
      first = !1;
    nodes.push(this.parseImportSpecifier());
  }
  return nodes;
};
pp$8.parseWithClause = function() {
  var nodes = [];
  if (!this.eat(types$1._with))
    return nodes;
  this.expect(types$1.braceL);
  var attributeKeys = {}, first = !0;
  while (!this.eat(types$1.braceR)) {
    if (!first) {
      if (this.expect(types$1.comma), this.afterTrailingComma(types$1.braceR))
        break;
    } else
      first = !1;
    var attr = this.parseImportAttribute(), keyName = attr.key.type === "Identifier" ? attr.key.name : attr.key.value;
    if (hasOwn(attributeKeys, keyName))
      this.raiseRecoverable(attr.key.start, "Duplicate attribute key '" + keyName + "'");
    attributeKeys[keyName] = !0, nodes.push(attr);
  }
  return nodes;
};
pp$8.parseImportAttribute = function() {
  var node = this.startNode();
  if (node.key = this.type === types$1.string ? this.parseExprAtom() : this.parseIdent(this.options.allowReserved !== "never"), this.expect(types$1.colon), this.type !== types$1.string)
    this.unexpected();
  return node.value = this.parseExprAtom(), this.finishNode(node, "ImportAttribute");
};
pp$8.parseModuleExportName = function() {
  if (this.options.ecmaVersion >= 13 && this.type === types$1.string) {
    var stringLiteral = this.parseLiteral(this.value);
    if (loneSurrogate.test(stringLiteral.value))
      this.raise(stringLiteral.start, "An export name cannot include a lone surrogate.");
    return stringLiteral;
  }
  return this.parseIdent(!0);
};
pp$8.adaptDirectivePrologue = function(statements) {
  for (var i = 0;i < statements.length && this.isDirectiveCandidate(statements[i]); ++i)
    statements[i].directive = statements[i].expression.raw.slice(1, -1);
};
pp$8.isDirectiveCandidate = function(statement) {
  return this.options.ecmaVersion >= 5 && statement.type === "ExpressionStatement" && statement.expression.type === "Literal" && typeof statement.expression.value === "string" && (this.input[statement.start] === '"' || this.input[statement.start] === "'");
};
var pp$7 = Parser.prototype;
pp$7.toAssignable = function(node, isBinding, refDestructuringErrors) {
  if (this.options.ecmaVersion >= 6 && node)
    switch (node.type) {
      case "Identifier":
        if (this.inAsync && node.name === "await")
          this.raise(node.start, "Cannot use 'await' as identifier inside an async function");
        break;
      case "ObjectPattern":
      case "ArrayPattern":
      case "AssignmentPattern":
      case "RestElement":
        break;
      case "ObjectExpression":
        if (node.type = "ObjectPattern", refDestructuringErrors)
          this.checkPatternErrors(refDestructuringErrors, !0);
        for (var i = 0, list = node.properties;i < list.length; i += 1) {
          var prop = list[i];
          if (this.toAssignable(prop, isBinding), prop.type === "RestElement" && (prop.argument.type === "ArrayPattern" || prop.argument.type === "ObjectPattern"))
            this.raise(prop.argument.start, "Unexpected token");
        }
        break;
      case "Property":
        if (node.kind !== "init")
          this.raise(node.key.start, "Object pattern can't contain getter or setter");
        this.toAssignable(node.value, isBinding);
        break;
      case "ArrayExpression":
        if (node.type = "ArrayPattern", refDestructuringErrors)
          this.checkPatternErrors(refDestructuringErrors, !0);
        this.toAssignableList(node.elements, isBinding);
        break;
      case "SpreadElement":
        if (node.type = "RestElement", this.toAssignable(node.argument, isBinding), node.argument.type === "AssignmentPattern")
          this.raise(node.argument.start, "Rest elements cannot have a default value");
        break;
      case "AssignmentExpression":
        if (node.operator !== "=")
          this.raise(node.left.end, "Only '=' operator can be used for specifying default value.");
        node.type = "AssignmentPattern", delete node.operator, this.toAssignable(node.left, isBinding);
        break;
      case "ParenthesizedExpression":
        this.toAssignable(node.expression, isBinding, refDestructuringErrors);
        break;
      case "ChainExpression":
        this.raiseRecoverable(node.start, "Optional chaining cannot appear in left-hand side");
        break;
      case "MemberExpression":
        if (!isBinding)
          break;
      default:
        this.raise(node.start, "Assigning to rvalue");
    }
  else if (refDestructuringErrors)
    this.checkPatternErrors(refDestructuringErrors, !0);
  return node;
};
pp$7.toAssignableList = function(exprList, isBinding) {
  var end = exprList.length;
  for (var i = 0;i < end; i++) {
    var elt = exprList[i];
    if (elt)
      this.toAssignable(elt, isBinding);
  }
  if (end) {
    var last = exprList[end - 1];
    if (this.options.ecmaVersion === 6 && isBinding && last && last.type === "RestElement" && last.argument.type !== "Identifier")
      this.unexpected(last.argument.start);
  }
  return exprList;
};
pp$7.parseSpread = function(refDestructuringErrors) {
  var node = this.startNode();
  return this.next(), node.argument = this.parseMaybeAssign(!1, refDestructuringErrors), this.finishNode(node, "SpreadElement");
};
pp$7.parseRestBinding = function() {
  var node = this.startNode();
  if (this.next(), this.options.ecmaVersion === 6 && this.type !== types$1.name)
    this.unexpected();
  return node.argument = this.parseBindingAtom(), this.finishNode(node, "RestElement");
};
pp$7.parseBindingAtom = function() {
  if (this.options.ecmaVersion >= 6)
    switch (this.type) {
      case types$1.bracketL:
        var node = this.startNode();
        return this.next(), node.elements = this.parseBindingList(types$1.bracketR, !0, !0), this.finishNode(node, "ArrayPattern");
      case types$1.braceL:
        return this.parseObj(!0);
    }
  return this.parseIdent();
};
pp$7.parseBindingList = function(close, allowEmpty, allowTrailingComma, allowModifiers) {
  var elts = [], first = !0;
  while (!this.eat(close)) {
    if (first)
      first = !1;
    else
      this.expect(types$1.comma);
    if (allowEmpty && this.type === types$1.comma)
      elts.push(null);
    else if (allowTrailingComma && this.afterTrailingComma(close))
      break;
    else if (this.type === types$1.ellipsis) {
      var rest = this.parseRestBinding();
      if (this.parseBindingListItem(rest), elts.push(rest), this.type === types$1.comma)
        this.raiseRecoverable(this.start, "Comma is not permitted after the rest element");
      this.expect(close);
      break;
    } else
      elts.push(this.parseAssignableListItem(allowModifiers));
  }
  return elts;
};
pp$7.parseAssignableListItem = function(allowModifiers) {
  var elem = this.parseMaybeDefault(this.start, this.startLoc);
  return this.parseBindingListItem(elem), elem;
};
pp$7.parseBindingListItem = function(param) {
  return param;
};
pp$7.parseMaybeDefault = function(startPos, startLoc, left) {
  if (left = left || this.parseBindingAtom(), this.options.ecmaVersion < 6 || !this.eat(types$1.eq))
    return left;
  var node = this.startNodeAt(startPos, startLoc);
  return node.left = left, node.right = this.parseMaybeAssign(), this.finishNode(node, "AssignmentPattern");
};
pp$7.checkLValSimple = function(expr, bindingType, checkClashes) {
  if (bindingType === void 0)
    bindingType = BIND_NONE;
  var isBind = bindingType !== BIND_NONE;
  switch (expr.type) {
    case "Identifier":
      if (this.strict && this.reservedWordsStrictBind.test(expr.name))
        this.raiseRecoverable(expr.start, (isBind ? "Binding " : "Assigning to ") + expr.name + " in strict mode");
      if (isBind) {
        if (bindingType === BIND_LEXICAL && expr.name === "let")
          this.raiseRecoverable(expr.start, "let is disallowed as a lexically bound name");
        if (checkClashes) {
          if (hasOwn(checkClashes, expr.name))
            this.raiseRecoverable(expr.start, "Argument name clash");
          checkClashes[expr.name] = !0;
        }
        if (bindingType !== BIND_OUTSIDE)
          this.declareName(expr.name, bindingType, expr.start);
      }
      break;
    case "ChainExpression":
      this.raiseRecoverable(expr.start, "Optional chaining cannot appear in left-hand side");
      break;
    case "MemberExpression":
      if (isBind)
        this.raiseRecoverable(expr.start, "Binding member expression");
      break;
    case "ParenthesizedExpression":
      if (isBind)
        this.raiseRecoverable(expr.start, "Binding parenthesized expression");
      return this.checkLValSimple(expr.expression, bindingType, checkClashes);
    default:
      this.raise(expr.start, (isBind ? "Binding" : "Assigning to") + " rvalue");
  }
};
pp$7.checkLValPattern = function(expr, bindingType, checkClashes) {
  if (bindingType === void 0)
    bindingType = BIND_NONE;
  switch (expr.type) {
    case "ObjectPattern":
      for (var i = 0, list = expr.properties;i < list.length; i += 1) {
        var prop = list[i];
        this.checkLValInnerPattern(prop, bindingType, checkClashes);
      }
      break;
    case "ArrayPattern":
      for (var i$1 = 0, list$1 = expr.elements;i$1 < list$1.length; i$1 += 1) {
        var elem = list$1[i$1];
        if (elem)
          this.checkLValInnerPattern(elem, bindingType, checkClashes);
      }
      break;
    default:
      this.checkLValSimple(expr, bindingType, checkClashes);
  }
};
pp$7.checkLValInnerPattern = function(expr, bindingType, checkClashes) {
  if (bindingType === void 0)
    bindingType = BIND_NONE;
  switch (expr.type) {
    case "Property":
      this.checkLValInnerPattern(expr.value, bindingType, checkClashes);
      break;
    case "AssignmentPattern":
      this.checkLValPattern(expr.left, bindingType, checkClashes);
      break;
    case "RestElement":
      this.checkLValPattern(expr.argument, bindingType, checkClashes);
      break;
    default:
      this.checkLValPattern(expr, bindingType, checkClashes);
  }
};
var TokContext = function(token, isExpr, preserveSpace, override, generator) {
  this.token = token, this.isExpr = !!isExpr, this.preserveSpace = !!preserveSpace, this.override = override, this.generator = !!generator;
}, types = {
  b_stat: new TokContext("{", !1),
  b_expr: new TokContext("{", !0),
  b_tmpl: new TokContext("${", !1),
  p_stat: new TokContext("(", !1),
  p_expr: new TokContext("(", !0),
  q_tmpl: new TokContext("`", !0, !0, function(p) {
    return p.tryReadTemplateToken();
  }),
  f_stat: new TokContext("function", !1),
  f_expr: new TokContext("function", !0),
  f_expr_gen: new TokContext("function", !0, !1, null, !0),
  f_gen: new TokContext("function", !1, !1, null, !0)
}, pp$6 = Parser.prototype;
pp$6.initialContext = function() {
  return [types.b_stat];
};
pp$6.curContext = function() {
  return this.context[this.context.length - 1];
};
pp$6.braceIsBlock = function(prevType) {
  var parent = this.curContext();
  if (parent === types.f_expr || parent === types.f_stat)
    return !0;
  if (prevType === types$1.colon && (parent === types.b_stat || parent === types.b_expr))
    return !parent.isExpr;
  if (prevType === types$1._return || prevType === types$1.name && this.exprAllowed)
    return lineBreak.test(this.input.slice(this.lastTokEnd, this.start));
  if (prevType === types$1._else || prevType === types$1.semi || prevType === types$1.eof || prevType === types$1.parenR || prevType === types$1.arrow)
    return !0;
  if (prevType === types$1.braceL)
    return parent === types.b_stat;
  if (prevType === types$1._var || prevType === types$1._const || prevType === types$1.name)
    return !1;
  return !this.exprAllowed;
};
pp$6.inGeneratorContext = function() {
  for (var i = this.context.length - 1;i >= 1; i--) {
    var context = this.context[i];
    if (context.token === "function")
      return context.generator;
  }
  return !1;
};
pp$6.updateContext = function(prevType) {
  var update, type = this.type;
  if (type.keyword && (prevType === types$1.dot || prevType === types$1.questionDot))
    this.exprAllowed = !1;
  else if (update = type.updateContext)
    update.call(this, prevType);
  else
    this.exprAllowed = type.beforeExpr;
};
pp$6.overrideContext = function(tokenCtx) {
  if (this.curContext() !== tokenCtx)
    this.context[this.context.length - 1] = tokenCtx;
};
types$1.parenR.updateContext = types$1.braceR.updateContext = function() {
  if (this.context.length === 1) {
    this.exprAllowed = !0;
    return;
  }
  var out = this.context.pop();
  if (out === types.b_stat && this.curContext().token === "function")
    out = this.context.pop();
  this.exprAllowed = !out.isExpr;
};
types$1.braceL.updateContext = function(prevType) {
  this.context.push(this.braceIsBlock(prevType) ? types.b_stat : types.b_expr), this.exprAllowed = !0;
};
types$1.dollarBraceL.updateContext = function() {
  this.context.push(types.b_tmpl), this.exprAllowed = !0;
};
types$1.parenL.updateContext = function(prevType) {
  var statementParens = prevType === types$1._if || prevType === types$1._for || prevType === types$1._with || prevType === types$1._while;
  this.context.push(statementParens ? types.p_stat : types.p_expr), this.exprAllowed = !0;
};
types$1.incDec.updateContext = function() {};
types$1._function.updateContext = types$1._class.updateContext = function(prevType) {
  if (prevType.beforeExpr && prevType !== types$1._else && !(prevType === types$1.semi && this.curContext() !== types.p_stat) && !(prevType === types$1._return && lineBreak.test(this.input.slice(this.lastTokEnd, this.start))) && !((prevType === types$1.colon || prevType === types$1.braceL) && this.curContext() === types.b_stat))
    this.context.push(types.f_expr);
  else
    this.context.push(types.f_stat);
  this.exprAllowed = !1;
};
types$1.colon.updateContext = function() {
  if (this.curContext().token === "function")
    this.context.pop();
  this.exprAllowed = !0;
};
types$1.backQuote.updateContext = function() {
  if (this.curContext() === types.q_tmpl)
    this.context.pop();
  else
    this.context.push(types.q_tmpl);
  this.exprAllowed = !1;
};
types$1.star.updateContext = function(prevType) {
  if (prevType === types$1._function) {
    var index = this.context.length - 1;
    if (this.context[index] === types.f_expr)
      this.context[index] = types.f_expr_gen;
    else
      this.context[index] = types.f_gen;
  }
  this.exprAllowed = !0;
};
types$1.name.updateContext = function(prevType) {
  var allowed = !1;
  if (this.options.ecmaVersion >= 6 && (prevType !== types$1.dot && prevType !== types$1.questionDot)) {
    if (this.value === "of" && !this.exprAllowed || this.value === "yield" && this.inGeneratorContext())
      allowed = !0;
  }
  this.exprAllowed = allowed;
};
var pp$5 = Parser.prototype;
pp$5.checkPropClash = function(prop, propHash, refDestructuringErrors) {
  if (this.options.ecmaVersion >= 9 && prop.type === "SpreadElement")
    return;
  if (this.options.ecmaVersion >= 6 && (prop.computed || prop.method || prop.shorthand))
    return;
  var key = prop.key, name;
  switch (key.type) {
    case "Identifier":
      name = key.name;
      break;
    case "Literal":
      name = String(key.value);
      break;
    default:
      return;
  }
  var kind = prop.kind;
  if (this.options.ecmaVersion >= 6) {
    if (name === "__proto__" && kind === "init") {
      if (propHash.proto)
        if (refDestructuringErrors) {
          if (refDestructuringErrors.doubleProto < 0)
            refDestructuringErrors.doubleProto = key.start;
        } else
          this.raiseRecoverable(key.start, "Redefinition of __proto__ property");
      propHash.proto = !0;
    }
    return;
  }
  name = "$" + name;
  var other = propHash[name];
  if (other) {
    var redefinition;
    if (kind === "init")
      redefinition = this.strict && other.init || other.get || other.set;
    else
      redefinition = other.init || other[kind];
    if (redefinition)
      this.raiseRecoverable(key.start, "Redefinition of property");
  } else
    other = propHash[name] = {
      init: !1,
      get: !1,
      set: !1
    };
  other[kind] = !0;
};
pp$5.parseExpression = function(forInit, refDestructuringErrors) {
  var this$1$1 = this;
  return this.catchStackOverflow(function() {
    var { start: startPos, startLoc } = this$1$1, expr = this$1$1.parseMaybeAssign(forInit, refDestructuringErrors);
    if (this$1$1.type === types$1.comma) {
      var node = this$1$1.startNodeAt(startPos, startLoc);
      node.expressions = [expr];
      while (this$1$1.eat(types$1.comma))
        node.expressions.push(this$1$1.parseMaybeAssign(forInit, refDestructuringErrors));
      return this$1$1.finishNode(node, "SequenceExpression");
    }
    return expr;
  });
};
pp$5.parseMaybeAssign = function(forInit, refDestructuringErrors, afterLeftParse) {
  if (this.isContextual("yield"))
    if (this.inGenerator)
      return this.parseYield(forInit);
    else
      this.exprAllowed = !1;
  var ownDestructuringErrors = !1, oldParenAssign = -1, oldTrailingComma = -1, oldDoubleProto = -1;
  if (refDestructuringErrors)
    oldParenAssign = refDestructuringErrors.parenthesizedAssign, oldTrailingComma = refDestructuringErrors.trailingComma, oldDoubleProto = refDestructuringErrors.doubleProto, refDestructuringErrors.parenthesizedAssign = refDestructuringErrors.trailingComma = -1;
  else
    refDestructuringErrors = new DestructuringErrors, ownDestructuringErrors = !0;
  var startPos = this.start, startLoc = this.startLoc;
  if (this.type === types$1.parenL || this.type === types$1.name)
    this.potentialArrowAt = this.start, this.potentialArrowInForAwait = forInit === "await";
  var left = this.parseMaybeConditional(forInit, refDestructuringErrors);
  if (afterLeftParse)
    left = afterLeftParse.call(this, left, startPos, startLoc);
  if (this.type.isAssign) {
    var node = this.startNodeAt(startPos, startLoc);
    if (node.operator = this.value, this.type === types$1.eq)
      left = this.toAssignable(left, !1, refDestructuringErrors);
    if (!ownDestructuringErrors) {
      if (refDestructuringErrors.parenthesizedAssign = refDestructuringErrors.trailingComma = -1, refDestructuringErrors.shorthandAssign >= left.start)
        refDestructuringErrors.shorthandAssign = -1;
      if (refDestructuringErrors.doubleProto >= left.start)
        refDestructuringErrors.doubleProto = -1;
    }
    if (this.type === types$1.eq)
      this.checkLValPattern(left);
    else
      this.checkLValSimple(left);
    if (node.left = left, this.next(), node.right = this.parseMaybeAssign(forInit), oldDoubleProto > -1)
      refDestructuringErrors.doubleProto = oldDoubleProto;
    if (oldTrailingComma > -1)
      refDestructuringErrors.trailingComma = oldTrailingComma;
    if (oldParenAssign > -1)
      refDestructuringErrors.parenthesizedAssign = oldParenAssign;
    return this.finishNode(node, "AssignmentExpression");
  } else if (ownDestructuringErrors)
    this.checkExpressionErrors(refDestructuringErrors, !0);
  if (oldParenAssign > -1)
    refDestructuringErrors.parenthesizedAssign = oldParenAssign;
  if (oldTrailingComma > -1)
    refDestructuringErrors.trailingComma = oldTrailingComma;
  return left;
};
pp$5.parseMaybeConditional = function(forInit, refDestructuringErrors) {
  var startPos = this.start, startLoc = this.startLoc, expr = this.parseExprOps(forInit, refDestructuringErrors);
  if (this.checkExpressionErrors(refDestructuringErrors))
    return expr;
  if (!(expr.type === "ArrowFunctionExpression" && expr.start === startPos) && this.eat(types$1.question)) {
    var node = this.startNodeAt(startPos, startLoc);
    return node.test = expr, node.consequent = this.parseMaybeAssign(), this.expect(types$1.colon), node.alternate = this.parseMaybeAssign(forInit), this.finishNode(node, "ConditionalExpression");
  }
  return expr;
};
pp$5.parseExprOps = function(forInit, refDestructuringErrors) {
  var startPos = this.start, startLoc = this.startLoc, expr = this.parseMaybeUnary(refDestructuringErrors, !1, !1, forInit);
  if (this.checkExpressionErrors(refDestructuringErrors))
    return expr;
  return expr.start === startPos && expr.type === "ArrowFunctionExpression" ? expr : this.parseExprOp(expr, startPos, startLoc, -1, forInit);
};
pp$5.parseExprOp = function(left, leftStartPos, leftStartLoc, minPrec, forInit) {
  var prec = this.type.binop;
  if (prec != null && (!forInit || this.type !== types$1._in)) {
    if (prec > minPrec) {
      var logical = this.type === types$1.logicalOR || this.type === types$1.logicalAND, coalesce = this.type === types$1.coalesce;
      if (coalesce)
        prec = types$1.logicalAND.binop;
      var op = this.value;
      this.next();
      var startPos = this.start, startLoc = this.startLoc, right = this.parseExprOp(this.parseMaybeUnary(null, !1, !1, forInit), startPos, startLoc, prec, forInit), node = this.buildBinary(leftStartPos, leftStartLoc, left, right, op, logical || coalesce);
      if (logical && this.type === types$1.coalesce || coalesce && (this.type === types$1.logicalOR || this.type === types$1.logicalAND))
        this.raiseRecoverable(this.start, "Logical expressions and coalesce expressions cannot be mixed. Wrap either by parentheses");
      return this.parseExprOp(node, leftStartPos, leftStartLoc, minPrec, forInit);
    }
  }
  return left;
};
pp$5.buildBinary = function(startPos, startLoc, left, right, op, logical) {
  if (right.type === "PrivateIdentifier")
    this.raise(right.start, "Private identifier can only be left side of binary expression");
  var node = this.startNodeAt(startPos, startLoc);
  return node.left = left, node.operator = op, node.right = right, this.finishNode(node, logical ? "LogicalExpression" : "BinaryExpression");
};
pp$5.parseMaybeUnary = function(refDestructuringErrors, sawUnary, incDec, forInit) {
  var startPos = this.start, startLoc = this.startLoc, expr;
  if (this.isContextual("await") && this.canAwait)
    expr = this.parseAwait(forInit), sawUnary = !0;
  else if (this.type.prefix) {
    var node = this.startNode(), update = this.type === types$1.incDec;
    if (node.operator = this.value, node.prefix = !0, this.next(), node.argument = this.parseMaybeUnary(null, !0, update, forInit), this.checkExpressionErrors(refDestructuringErrors, !0), update)
      this.checkLValSimple(node.argument);
    else if (this.strict && node.operator === "delete" && isLocalVariableAccess(node.argument))
      this.raiseRecoverable(node.start, "Deleting local variable in strict mode");
    else if (node.operator === "delete" && isPrivateFieldAccess(node.argument))
      this.raiseRecoverable(node.start, "Private fields can not be deleted");
    else
      sawUnary = !0;
    expr = this.finishNode(node, update ? "UpdateExpression" : "UnaryExpression");
  } else if (!sawUnary && this.type === types$1.privateId) {
    if ((forInit || this.privateNameStack.length === 0) && this.options.checkPrivateFields)
      this.unexpected();
    if (expr = this.parsePrivateIdent(), this.type !== types$1._in)
      this.unexpected();
  } else {
    if (expr = this.parseExprSubscripts(refDestructuringErrors, forInit), this.checkExpressionErrors(refDestructuringErrors))
      return expr;
    while (this.type.postfix && !this.canInsertSemicolon()) {
      var node$1 = this.startNodeAt(startPos, startLoc);
      node$1.operator = this.value, node$1.prefix = !1, node$1.argument = expr, this.checkLValSimple(expr), this.next(), expr = this.finishNode(node$1, "UpdateExpression");
    }
  }
  if (!incDec && !(expr.type === "ArrowFunctionExpression" && expr.start === startPos) && this.eat(types$1.starstar))
    if (sawUnary)
      this.unexpected(this.lastTokStart);
    else
      return this.buildBinary(startPos, startLoc, expr, this.parseMaybeUnary(null, !1, !1, forInit), "**", !1);
  else
    return expr;
};
function isLocalVariableAccess(node) {
  return node.type === "Identifier" || node.type === "ParenthesizedExpression" && isLocalVariableAccess(node.expression);
}
function isPrivateFieldAccess(node) {
  return node.type === "MemberExpression" && node.property.type === "PrivateIdentifier" || node.type === "ChainExpression" && isPrivateFieldAccess(node.expression) || node.type === "ParenthesizedExpression" && isPrivateFieldAccess(node.expression);
}
pp$5.parseExprSubscripts = function(refDestructuringErrors, forInit) {
  var startPos = this.start, startLoc = this.startLoc, oldDoubleProto = -1, oldShorthandAssign = -1;
  if (refDestructuringErrors)
    oldDoubleProto = refDestructuringErrors.doubleProto, oldShorthandAssign = refDestructuringErrors.shorthandAssign, refDestructuringErrors.doubleProto = refDestructuringErrors.shorthandAssign = -1;
  var expr = this.parseExprAtom(refDestructuringErrors, forInit);
  if (expr.type === "ArrowFunctionExpression" && this.input.slice(this.lastTokStart, this.lastTokEnd) !== ")")
    return expr;
  var result = this.parseSubscripts(expr, startPos, startLoc, !1, forInit);
  if (refDestructuringErrors) {
    if (result.end > expr.end) {
      if (this.checkExpressionErrors(refDestructuringErrors, !0), refDestructuringErrors.parenthesizedAssign >= result.start)
        refDestructuringErrors.parenthesizedAssign = -1;
      if (refDestructuringErrors.parenthesizedBind >= result.start)
        refDestructuringErrors.parenthesizedBind = -1;
      if (refDestructuringErrors.trailingComma >= result.start)
        refDestructuringErrors.trailingComma = -1;
    }
    if (oldDoubleProto > -1)
      refDestructuringErrors.doubleProto = oldDoubleProto;
    if (oldShorthandAssign > -1)
      refDestructuringErrors.shorthandAssign = oldShorthandAssign;
  }
  return result;
};
pp$5.parseSubscripts = function(base, startPos, startLoc, noCalls, forInit) {
  var maybeAsyncArrow = this.options.ecmaVersion >= 8 && base.type === "Identifier" && base.name === "async" && this.lastTokEnd === base.end && !this.canInsertSemicolon() && base.end - base.start === 5 && this.potentialArrowAt === base.start, optionalChained = !1;
  while (!0) {
    var element = this.parseSubscript(base, startPos, startLoc, noCalls, maybeAsyncArrow, optionalChained, forInit);
    if (element.optional)
      optionalChained = !0;
    if (element.end === base.end || element.type === "ArrowFunctionExpression") {
      if (optionalChained) {
        var chainNode = this.startNodeAt(startPos, startLoc);
        chainNode.expression = element, element = this.finishNode(chainNode, "ChainExpression");
      }
      return element;
    }
    base = element, maybeAsyncArrow = !1;
  }
};
pp$5.shouldParseAsyncArrow = function() {
  return !this.canInsertSemicolon() && this.eat(types$1.arrow);
};
pp$5.parseSubscriptAsyncArrow = function(startPos, startLoc, exprList, forInit) {
  return this.parseArrowExpression(this.startNodeAt(startPos, startLoc), exprList, !0, forInit);
};
pp$5.parseSubscript = function(base, startPos, startLoc, noCalls, maybeAsyncArrow, optionalChained, forInit) {
  var optionalSupported = this.options.ecmaVersion >= 11, optional = optionalSupported && this.eat(types$1.questionDot);
  if (noCalls && optional)
    this.raise(this.lastTokStart, "Optional chaining cannot appear in the callee of new expressions");
  var computed = this.eat(types$1.bracketL);
  if (computed || optional && this.type !== types$1.parenL && this.type !== types$1.backQuote || this.eat(types$1.dot)) {
    var node = this.startNodeAt(startPos, startLoc);
    if (node.object = base, computed)
      node.property = this.parseExpression(), this.expect(types$1.bracketR);
    else if (this.type === types$1.privateId && base.type !== "Super")
      node.property = this.parsePrivateIdent();
    else
      node.property = this.parseIdent(this.options.allowReserved !== "never");
    if (node.computed = !!computed, optionalSupported)
      node.optional = optional;
    base = this.finishNode(node, "MemberExpression");
  } else if (!noCalls && this.eat(types$1.parenL)) {
    var refDestructuringErrors = new DestructuringErrors, oldYieldPos = this.yieldPos, oldAwaitPos = this.awaitPos, oldAwaitIdentPos = this.awaitIdentPos;
    this.yieldPos = 0, this.awaitPos = 0, this.awaitIdentPos = 0;
    var exprList = this.parseExprList(types$1.parenR, this.options.ecmaVersion >= 8, !1, refDestructuringErrors);
    if (maybeAsyncArrow && !optional && this.shouldParseAsyncArrow()) {
      if (this.checkPatternErrors(refDestructuringErrors, !1), this.checkYieldAwaitInDefaultParams(), this.awaitIdentPos > 0)
        this.raise(this.awaitIdentPos, "Cannot use 'await' as identifier inside an async function");
      return this.yieldPos = oldYieldPos, this.awaitPos = oldAwaitPos, this.awaitIdentPos = oldAwaitIdentPos, this.parseSubscriptAsyncArrow(startPos, startLoc, exprList, forInit);
    }
    this.checkExpressionErrors(refDestructuringErrors, !0), this.yieldPos = oldYieldPos || this.yieldPos, this.awaitPos = oldAwaitPos || this.awaitPos, this.awaitIdentPos = oldAwaitIdentPos || this.awaitIdentPos;
    var node$1 = this.startNodeAt(startPos, startLoc);
    if (node$1.callee = base, node$1.arguments = exprList, optionalSupported)
      node$1.optional = optional;
    base = this.finishNode(node$1, "CallExpression");
  } else if (this.type === types$1.backQuote) {
    if (optional || optionalChained)
      this.raise(this.start, "Optional chaining cannot appear in the tag of tagged template expressions");
    var node$2 = this.startNodeAt(startPos, startLoc);
    node$2.tag = base, node$2.quasi = this.parseTemplate({ isTagged: !0 }), base = this.finishNode(node$2, "TaggedTemplateExpression");
  }
  return base;
};
pp$5.parseExprAtom = function(refDestructuringErrors, forInit, forNew) {
  if (this.type === types$1.slash)
    this.readRegexp();
  var node, canBeArrow = this.potentialArrowAt === this.start;
  switch (this.type) {
    case types$1._super:
      if (!this.allowSuper)
        this.raise(this.start, "'super' keyword outside a method");
      if (node = this.startNode(), this.next(), this.type === types$1.parenL && !this.allowDirectSuper)
        this.raise(node.start, "super() call outside constructor of a subclass");
      if (this.type !== types$1.dot && this.type !== types$1.bracketL && this.type !== types$1.parenL)
        this.unexpected();
      return this.finishNode(node, "Super");
    case types$1._this:
      return node = this.startNode(), this.next(), this.finishNode(node, "ThisExpression");
    case types$1.name:
      var startPos = this.start, startLoc = this.startLoc, containsEsc = this.containsEsc, id = this.parseIdent(!1);
      if (this.options.ecmaVersion >= 8 && !containsEsc && id.name === "async" && !this.canInsertSemicolon() && this.type === types$1._function)
        return this.overrideContext(types.f_expr), this.next(), this.parseFunction(this.startNodeAt(startPos, startLoc), 0, !1, !0, forInit);
      if (canBeArrow && !this.canInsertSemicolon()) {
        if (this.eat(types$1.arrow))
          return this.parseArrowExpression(this.startNodeAt(startPos, startLoc), [id], !1, forInit);
        if (this.options.ecmaVersion >= 8 && id.name === "async" && this.type === types$1.name && !containsEsc && (!this.potentialArrowInForAwait || this.value !== "of" || this.containsEsc)) {
          if (id = this.parseIdent(!1), this.canInsertSemicolon() || !this.eat(types$1.arrow))
            this.unexpected();
          return this.parseArrowExpression(this.startNodeAt(startPos, startLoc), [id], !0, forInit);
        }
      }
      return id;
    case types$1.regexp:
      var value = this.value;
      return node = this.parseLiteral(value.value), node.regex = { pattern: value.pattern, flags: value.flags }, node;
    case types$1.num:
    case types$1.string:
      return this.parseLiteral(this.value);
    case types$1._null:
    case types$1._true:
    case types$1._false:
      return node = this.startNode(), node.value = this.type === types$1._null ? null : this.type === types$1._true, node.raw = this.type.keyword, this.next(), this.finishNode(node, "Literal");
    case types$1.parenL:
      var start = this.start, expr = this.parseParenAndDistinguishExpression(canBeArrow, forInit);
      if (refDestructuringErrors) {
        if (refDestructuringErrors.parenthesizedAssign < 0 && !this.isSimpleAssignTarget(expr))
          refDestructuringErrors.parenthesizedAssign = start;
        if (refDestructuringErrors.parenthesizedBind < 0)
          refDestructuringErrors.parenthesizedBind = start;
      }
      return expr;
    case types$1.bracketL:
      return node = this.startNode(), this.next(), node.elements = this.parseExprList(types$1.bracketR, !0, !0, refDestructuringErrors), this.finishNode(node, "ArrayExpression");
    case types$1.braceL:
      return this.overrideContext(types.b_expr), this.parseObj(!1, refDestructuringErrors);
    case types$1._function:
      return node = this.startNode(), this.next(), this.parseFunction(node, 0);
    case types$1._class:
      return this.parseClass(this.startNode(), !1);
    case types$1._new:
      return this.parseNew();
    case types$1.backQuote:
      return this.parseTemplate();
    case types$1._import:
      if (this.options.ecmaVersion >= 11)
        return this.parseExprImport(forNew);
      else
        return this.unexpected();
    default:
      return this.parseExprAtomDefault();
  }
};
pp$5.parseExprAtomDefault = function() {
  this.unexpected();
};
pp$5.parseExprImport = function(forNew) {
  var node = this.startNode();
  if (this.containsEsc)
    this.raiseRecoverable(this.start, "Escape sequence in keyword import");
  if (this.next(), this.type === types$1.parenL && !forNew)
    return this.parseDynamicImport(node);
  else if (this.type === types$1.dot) {
    var meta = this.startNodeAt(node.start, node.loc && node.loc.start);
    return meta.name = "import", node.meta = this.finishNode(meta, "Identifier"), this.parseImportMeta(node);
  } else
    this.unexpected();
};
pp$5.parseDynamicImport = function(node) {
  if (this.next(), node.source = this.parseMaybeAssign(), this.options.ecmaVersion >= 16)
    if (!this.eat(types$1.parenR))
      if (this.expect(types$1.comma), !this.afterTrailingComma(types$1.parenR)) {
        if (node.options = this.parseMaybeAssign(), !this.eat(types$1.parenR)) {
          if (this.expect(types$1.comma), !this.afterTrailingComma(types$1.parenR))
            this.unexpected();
        }
      } else
        node.options = null;
    else
      node.options = null;
  else if (!this.eat(types$1.parenR)) {
    var errorPos = this.start;
    if (this.eat(types$1.comma) && this.eat(types$1.parenR))
      this.raiseRecoverable(errorPos, "Trailing comma is not allowed in import()");
    else
      this.unexpected(errorPos);
  }
  return this.finishNode(node, "ImportExpression");
};
pp$5.parseImportMeta = function(node) {
  this.next();
  var containsEsc = this.containsEsc;
  if (node.property = this.parseIdent(!0), node.property.name !== "meta")
    this.raiseRecoverable(node.property.start, "The only valid meta property for import is 'import.meta'");
  if (containsEsc)
    this.raiseRecoverable(node.start, "'import.meta' must not contain escaped characters");
  if (this.options.sourceType !== "module" && !this.options.allowImportExportEverywhere)
    this.raiseRecoverable(node.start, "Cannot use 'import.meta' outside a module");
  return this.finishNode(node, "MetaProperty");
};
pp$5.parseLiteral = function(value) {
  var node = this.startNode();
  if (node.value = value, node.raw = this.input.slice(this.start, this.end), node.raw.charCodeAt(node.raw.length - 1) === 110)
    node.bigint = node.value != null ? node.value.toString() : node.raw.slice(0, -1).replace(/_/g, "");
  return this.next(), this.finishNode(node, "Literal");
};
pp$5.parseParenExpression = function() {
  this.expect(types$1.parenL);
  var val = this.parseExpression();
  return this.expect(types$1.parenR), val;
};
pp$5.shouldParseArrow = function(exprList) {
  return !this.canInsertSemicolon();
};
pp$5.parseParenAndDistinguishExpression = function(canBeArrow, forInit) {
  var startPos = this.start, startLoc = this.startLoc, val, allowTrailingComma = this.options.ecmaVersion >= 8;
  if (this.options.ecmaVersion >= 6) {
    this.next();
    var innerStartPos = this.start, innerStartLoc = this.startLoc, exprList = [], first = !0, lastIsComma = !1, refDestructuringErrors = new DestructuringErrors, oldYieldPos = this.yieldPos, oldAwaitPos = this.awaitPos, spreadStart;
    this.yieldPos = 0, this.awaitPos = 0;
    while (this.type !== types$1.parenR)
      if (first ? first = !1 : this.expect(types$1.comma), allowTrailingComma && this.afterTrailingComma(types$1.parenR, !0)) {
        lastIsComma = !0;
        break;
      } else if (this.type === types$1.ellipsis) {
        if (spreadStart = this.start, exprList.push(this.parseParenItem(this.parseRestBinding())), this.type === types$1.comma)
          this.raiseRecoverable(this.start, "Comma is not permitted after the rest element");
        break;
      } else
        exprList.push(this.parseMaybeAssign(!1, refDestructuringErrors, this.parseParenItem));
    var innerEndPos = this.lastTokEnd, innerEndLoc = this.lastTokEndLoc;
    if (this.expect(types$1.parenR), canBeArrow && this.shouldParseArrow(exprList) && this.eat(types$1.arrow))
      return this.checkPatternErrors(refDestructuringErrors, !1), this.checkYieldAwaitInDefaultParams(), this.yieldPos = oldYieldPos, this.awaitPos = oldAwaitPos, this.parseParenArrowList(startPos, startLoc, exprList, forInit);
    if (!exprList.length || lastIsComma)
      this.unexpected(this.lastTokStart);
    if (spreadStart)
      this.unexpected(spreadStart);
    if (this.checkExpressionErrors(refDestructuringErrors, !0), this.yieldPos = oldYieldPos || this.yieldPos, this.awaitPos = oldAwaitPos || this.awaitPos, exprList.length > 1)
      val = this.startNodeAt(innerStartPos, innerStartLoc), val.expressions = exprList, this.finishNodeAt(val, "SequenceExpression", innerEndPos, innerEndLoc);
    else
      val = exprList[0];
  } else
    val = this.parseParenExpression();
  if (this.options.preserveParens) {
    var par = this.startNodeAt(startPos, startLoc);
    return par.expression = val, this.finishNode(par, "ParenthesizedExpression");
  } else
    return val;
};
pp$5.parseParenItem = function(item) {
  return item;
};
pp$5.parseParenArrowList = function(startPos, startLoc, exprList, forInit) {
  return this.parseArrowExpression(this.startNodeAt(startPos, startLoc), exprList, !1, forInit);
};
var empty = [];
pp$5.parseNew = function() {
  if (this.containsEsc)
    this.raiseRecoverable(this.start, "Escape sequence in keyword new");
  var node = this.startNode();
  if (this.next(), this.options.ecmaVersion >= 6 && this.type === types$1.dot) {
    var meta = this.startNodeAt(node.start, node.loc && node.loc.start);
    meta.name = "new", node.meta = this.finishNode(meta, "Identifier"), this.next();
    var containsEsc = this.containsEsc;
    if (node.property = this.parseIdent(!0), node.property.name !== "target")
      this.raiseRecoverable(node.property.start, "The only valid meta property for new is 'new.target'");
    if (containsEsc)
      this.raiseRecoverable(node.start, "'new.target' must not contain escaped characters");
    if (!this.allowNewDotTarget)
      this.raiseRecoverable(node.start, "'new.target' can only be used in functions and class static block");
    return this.finishNode(node, "MetaProperty");
  }
  var startPos = this.start, startLoc = this.startLoc;
  if (node.callee = this.parseSubscripts(this.parseExprAtom(null, !1, !0), startPos, startLoc, !0, !1), node.callee.type === "Super")
    this.raiseRecoverable(startPos, "Invalid use of 'super'");
  if (this.eat(types$1.parenL))
    node.arguments = this.parseExprList(types$1.parenR, this.options.ecmaVersion >= 8, !1);
  else
    node.arguments = empty;
  return this.finishNode(node, "NewExpression");
};
pp$5.parseTemplateElement = function(ref) {
  var isTagged = ref.isTagged, elem = this.startNode();
  if (this.type === types$1.invalidTemplate) {
    if (!isTagged)
      this.raiseRecoverable(this.start, "Bad escape sequence in untagged template literal");
    elem.value = {
      raw: this.value.replace(/\r\n?/g, `
`),
      cooked: null
    };
  } else
    elem.value = {
      raw: this.input.slice(this.start, this.end).replace(/\r\n?/g, `
`),
      cooked: this.value
    };
  return this.next(), elem.tail = this.type === types$1.backQuote, this.finishNode(elem, "TemplateElement");
};
pp$5.parseTemplate = function(ref) {
  if (ref === void 0)
    ref = {};
  var isTagged = ref.isTagged;
  if (isTagged === void 0)
    isTagged = !1;
  var node = this.startNode();
  this.next(), node.expressions = [];
  var curElt = this.parseTemplateElement({ isTagged });
  node.quasis = [curElt];
  while (!curElt.tail) {
    if (this.type === types$1.eof)
      this.raise(this.pos, "Unterminated template literal");
    this.expect(types$1.dollarBraceL), node.expressions.push(this.parseExpression()), this.expect(types$1.braceR), node.quasis.push(curElt = this.parseTemplateElement({ isTagged }));
  }
  return this.next(), this.finishNode(node, "TemplateLiteral");
};
pp$5.isAsyncProp = function(prop) {
  return !prop.computed && prop.key.type === "Identifier" && prop.key.name === "async" && (this.type === types$1.name || this.type === types$1.num || this.type === types$1.string || this.type === types$1.bracketL || this.type.keyword || this.options.ecmaVersion >= 9 && this.type === types$1.star) && !lineBreak.test(this.input.slice(this.lastTokEnd, this.start));
};
pp$5.parseObj = function(isPattern, refDestructuringErrors) {
  var node = this.startNode(), first = !0, propHash = {};
  node.properties = [], this.next();
  while (!this.eat(types$1.braceR)) {
    if (!first) {
      if (this.expect(types$1.comma), this.options.ecmaVersion >= 5 && this.afterTrailingComma(types$1.braceR))
        break;
    } else
      first = !1;
    var prop = this.parseProperty(isPattern, refDestructuringErrors);
    if (!isPattern)
      this.checkPropClash(prop, propHash, refDestructuringErrors);
    node.properties.push(prop);
  }
  return this.finishNode(node, isPattern ? "ObjectPattern" : "ObjectExpression");
};
pp$5.parseProperty = function(isPattern, refDestructuringErrors) {
  var prop = this.startNode(), isGenerator, isAsync, startPos, startLoc;
  if (this.options.ecmaVersion >= 9 && this.eat(types$1.ellipsis)) {
    if (isPattern) {
      if (prop.argument = this.parseIdent(!1), this.type === types$1.comma)
        this.raiseRecoverable(this.start, "Comma is not permitted after the rest element");
      return this.finishNode(prop, "RestElement");
    }
    if (prop.argument = this.parseMaybeAssign(!1, refDestructuringErrors), this.type === types$1.comma && refDestructuringErrors && refDestructuringErrors.trailingComma < 0)
      refDestructuringErrors.trailingComma = this.start;
    return this.finishNode(prop, "SpreadElement");
  }
  if (this.options.ecmaVersion >= 6) {
    if (prop.method = !1, prop.shorthand = !1, isPattern || refDestructuringErrors)
      startPos = this.start, startLoc = this.startLoc;
    if (!isPattern)
      isGenerator = this.eat(types$1.star);
  }
  var containsEsc = this.containsEsc;
  if (this.parsePropertyName(prop), !isPattern && !containsEsc && this.options.ecmaVersion >= 8 && !isGenerator && this.isAsyncProp(prop))
    isAsync = !0, isGenerator = this.options.ecmaVersion >= 9 && this.eat(types$1.star), this.parsePropertyName(prop);
  else
    isAsync = !1;
  return this.parsePropertyValue(prop, isPattern, isGenerator, isAsync, startPos, startLoc, refDestructuringErrors, containsEsc), this.finishNode(prop, "Property");
};
pp$5.parseGetterSetter = function(prop) {
  var kind = prop.key.name;
  this.parsePropertyName(prop), prop.value = this.parseMethod(!1), prop.kind = kind;
  var paramCount = prop.kind === "get" ? 0 : 1;
  if (prop.value.params.length !== paramCount) {
    var start = prop.value.start;
    if (prop.kind === "get")
      this.raiseRecoverable(start, "getter should have no params");
    else
      this.raiseRecoverable(start, "setter should have exactly one param");
  } else if (prop.kind === "set" && prop.value.params[0].type === "RestElement")
    this.raiseRecoverable(prop.value.params[0].start, "Setter cannot use rest params");
};
pp$5.parsePropertyValue = function(prop, isPattern, isGenerator, isAsync, startPos, startLoc, refDestructuringErrors, containsEsc) {
  if ((isGenerator || isAsync) && this.type === types$1.colon)
    this.unexpected();
  if (this.eat(types$1.colon))
    prop.value = isPattern ? this.parseMaybeDefault(this.start, this.startLoc) : this.parseMaybeAssign(!1, refDestructuringErrors), prop.kind = "init";
  else if (this.options.ecmaVersion >= 6 && this.type === types$1.parenL) {
    if (isPattern)
      this.unexpected();
    prop.method = !0, prop.value = this.parseMethod(isGenerator, isAsync), prop.kind = "init";
  } else if (!isPattern && !containsEsc && this.options.ecmaVersion >= 5 && !prop.computed && prop.key.type === "Identifier" && (prop.key.name === "get" || prop.key.name === "set") && (this.type !== types$1.comma && this.type !== types$1.braceR && this.type !== types$1.eq)) {
    if (isGenerator || isAsync)
      this.unexpected();
    this.parseGetterSetter(prop);
  } else if (this.options.ecmaVersion >= 6 && !prop.computed && prop.key.type === "Identifier") {
    if (isGenerator || isAsync)
      this.unexpected();
    if (this.checkUnreserved(prop.key), prop.key.name === "await" && !this.awaitIdentPos)
      this.awaitIdentPos = startPos;
    if (isPattern)
      prop.value = this.parseMaybeDefault(startPos, startLoc, this.copyNode(prop.key));
    else if (this.type === types$1.eq && refDestructuringErrors) {
      if (refDestructuringErrors.shorthandAssign < 0)
        refDestructuringErrors.shorthandAssign = this.start;
      prop.value = this.parseMaybeDefault(startPos, startLoc, this.copyNode(prop.key));
    } else
      prop.value = this.copyNode(prop.key);
    prop.kind = "init", prop.shorthand = !0;
  } else
    this.unexpected();
};
pp$5.parsePropertyName = function(prop) {
  if (this.options.ecmaVersion >= 6)
    if (this.eat(types$1.bracketL))
      return prop.computed = !0, prop.key = this.parseMaybeAssign(), this.expect(types$1.bracketR), prop.key;
    else
      prop.computed = !1;
  return prop.key = this.type === types$1.num || this.type === types$1.string ? this.parseExprAtom() : this.parseIdent(this.options.allowReserved !== "never");
};
pp$5.initFunction = function(node) {
  if (node.id = null, this.options.ecmaVersion >= 6)
    node.generator = node.expression = !1;
  if (this.options.ecmaVersion >= 8)
    node.async = !1;
};
pp$5.parseMethod = function(isGenerator, isAsync, allowDirectSuper) {
  var node = this.startNode(), oldYieldPos = this.yieldPos, oldAwaitPos = this.awaitPos, oldAwaitIdentPos = this.awaitIdentPos;
  if (this.initFunction(node), this.options.ecmaVersion >= 6)
    node.generator = isGenerator;
  if (this.options.ecmaVersion >= 8)
    node.async = !!isAsync;
  return this.yieldPos = 0, this.awaitPos = 0, this.awaitIdentPos = 0, this.enterScope(functionFlags(isAsync, node.generator) | SCOPE_SUPER | (allowDirectSuper ? SCOPE_DIRECT_SUPER : 0)), this.expect(types$1.parenL), node.params = this.parseBindingList(types$1.parenR, !1, this.options.ecmaVersion >= 8), this.checkYieldAwaitInDefaultParams(), this.parseFunctionBody(node, !1, !0, !1), this.yieldPos = oldYieldPos, this.awaitPos = oldAwaitPos, this.awaitIdentPos = oldAwaitIdentPos, this.finishNode(node, "FunctionExpression");
};
pp$5.parseArrowExpression = function(node, params, isAsync, forInit) {
  var oldYieldPos = this.yieldPos, oldAwaitPos = this.awaitPos, oldAwaitIdentPos = this.awaitIdentPos;
  if (this.enterScope(functionFlags(isAsync, !1) | SCOPE_ARROW), this.initFunction(node), this.options.ecmaVersion >= 8)
    node.async = !!isAsync;
  return this.yieldPos = 0, this.awaitPos = 0, this.awaitIdentPos = 0, node.params = this.toAssignableList(params, !0), this.parseFunctionBody(node, !0, !1, forInit), this.yieldPos = oldYieldPos, this.awaitPos = oldAwaitPos, this.awaitIdentPos = oldAwaitIdentPos, this.finishNode(node, "ArrowFunctionExpression");
};
pp$5.parseFunctionBody = function(node, isArrowFunction, isMethod, forInit) {
  var isExpression = isArrowFunction && this.type !== types$1.braceL, oldStrict = this.strict, useStrict = !1;
  if (isExpression)
    node.body = this.parseMaybeAssign(forInit), node.expression = !0, this.checkParams(node, !1);
  else {
    var nonSimple = this.options.ecmaVersion >= 7 && !this.isSimpleParamList(node.params);
    if (!oldStrict || nonSimple) {
      if (useStrict = this.strictDirective(this.end), useStrict && nonSimple)
        this.raiseRecoverable(node.start, "Illegal 'use strict' directive in function with non-simple parameter list");
    }
    var oldLabels = this.labels;
    if (this.labels = [], useStrict)
      this.strict = !0;
    if (this.checkParams(node, !oldStrict && !useStrict && !isArrowFunction && !isMethod && this.isSimpleParamList(node.params)), this.strict && node.id)
      this.checkLValSimple(node.id, BIND_OUTSIDE);
    node.body = this.parseBlock(!1, void 0, useStrict && !oldStrict), node.expression = !1, this.adaptDirectivePrologue(node.body.body), this.labels = oldLabels;
  }
  this.exitScope();
};
pp$5.isSimpleParamList = function(params) {
  for (var i = 0, list = params;i < list.length; i += 1) {
    var param = list[i];
    if (param.type !== "Identifier")
      return !1;
  }
  return !0;
};
pp$5.checkParams = function(node, allowDuplicates) {
  var nameHash = Object.create(null);
  for (var i = 0, list = node.params;i < list.length; i += 1) {
    var param = list[i];
    this.checkLValInnerPattern(param, BIND_VAR, allowDuplicates ? null : nameHash);
  }
};
pp$5.parseExprList = function(close, allowTrailingComma, allowEmpty, refDestructuringErrors) {
  var elts = [], first = !0;
  while (!this.eat(close)) {
    if (!first) {
      if (this.expect(types$1.comma), allowTrailingComma && this.afterTrailingComma(close))
        break;
    } else
      first = !1;
    var elt = void 0;
    if (allowEmpty && this.type === types$1.comma)
      elt = null;
    else if (this.type === types$1.ellipsis) {
      if (elt = this.parseSpread(refDestructuringErrors), refDestructuringErrors && this.type === types$1.comma && refDestructuringErrors.trailingComma < 0)
        refDestructuringErrors.trailingComma = this.start;
    } else
      elt = this.parseMaybeAssign(!1, refDestructuringErrors);
    elts.push(elt);
  }
  return elts;
};
pp$5.checkUnreserved = function(ref) {
  var { start, end, name } = ref;
  if (this.inGenerator && name === "yield")
    this.raiseRecoverable(start, "Cannot use 'yield' as identifier inside a generator");
  if (this.inAsync && name === "await")
    this.raiseRecoverable(start, "Cannot use 'await' as identifier inside an async function");
  var isArgumentsID = name === "arguments" && !(start === this.statementStart && this.type === types$1.colon);
  if (!(this.currentThisScope().flags & SCOPE_VAR) && isArgumentsID)
    this.raiseRecoverable(start, "Cannot use 'arguments' in class field initializer");
  if (this.inClassStaticBlock && (isArgumentsID || name === "await"))
    this.raise(start, "Cannot use " + name + " in class static initialization block");
  if (this.keywords.test(name))
    this.raise(start, "Unexpected keyword '" + name + "'");
  if (this.options.ecmaVersion < 6 && this.input.slice(start, end).indexOf("\\") !== -1)
    return;
  var re = this.strict ? this.reservedWordsStrict : this.reservedWords;
  if (re.test(name)) {
    if (!this.inAsync && name === "await")
      this.raiseRecoverable(start, "Cannot use keyword 'await' outside an async function");
    this.raiseRecoverable(start, "The keyword '" + name + "' is reserved");
  }
};
pp$5.parseIdent = function(liberal) {
  var node = this.parseIdentNode();
  if (this.next(!!liberal), this.finishNode(node, "Identifier"), !liberal) {
    if (this.checkUnreserved(node), node.name === "await" && !this.awaitIdentPos)
      this.awaitIdentPos = node.start;
  }
  return node;
};
pp$5.parseIdentNode = function() {
  var node = this.startNode();
  if (this.type === types$1.name)
    node.name = this.value;
  else if (this.type.keyword) {
    if (node.name = this.type.keyword, (node.name === "class" || node.name === "function") && !(this.lastTokEnd === this.lastTokStart + 1 && this.input.charCodeAt(this.lastTokStart) === 46 || this.lastTokEnd === this.lastTokStart + 2 && this.input.slice(this.lastTokStart, this.lastTokEnd) === "?."))
      this.context.pop();
    this.type = types$1.name;
  } else
    this.unexpected();
  return node;
};
pp$5.parsePrivateIdent = function() {
  var node = this.startNode();
  if (this.type === types$1.privateId)
    node.name = this.value;
  else
    this.unexpected();
  if (this.next(), this.finishNode(node, "PrivateIdentifier"), this.options.checkPrivateFields)
    if (this.privateNameStack.length === 0)
      this.raise(node.start, "Private field '#" + node.name + "' must be declared in an enclosing class");
    else
      this.privateNameStack[this.privateNameStack.length - 1].used.push(node);
  return node;
};
pp$5.parseYield = function(forInit) {
  if (!this.yieldPos)
    this.yieldPos = this.start;
  var node = this.startNode();
  if (this.next(), this.type === types$1.semi || this.canInsertSemicolon() || this.type !== types$1.star && !this.type.startsExpr)
    node.delegate = !1, node.argument = null;
  else
    node.delegate = this.eat(types$1.star), node.argument = this.parseMaybeAssign(forInit);
  return this.finishNode(node, "YieldExpression");
};
pp$5.parseAwait = function(forInit) {
  if (!this.awaitPos)
    this.awaitPos = this.start;
  var node = this.startNode();
  return this.next(), node.argument = this.parseMaybeUnary(null, !0, !1, forInit), this.finishNode(node, "AwaitExpression");
};
var pp$4 = Parser.prototype;
pp$4.raise = function(pos, message) {
  var loc = getLineInfo(this.input, pos);
  if (message += " (" + loc.line + ":" + loc.column + ")", this.sourceFile)
    message += " in " + this.sourceFile;
  var err = SyntaxError(message);
  throw err.pos = pos, err.loc = loc, err.raisedAt = this.pos, err;
};
pp$4.raiseRecoverable = pp$4.raise;
pp$4.curPosition = function() {
  if (this.options.locations)
    return new Position(this.curLine, this.pos - this.lineStart);
};
var pp$3 = Parser.prototype, Scope = function(flags) {
  this.flags = flags, this.var = [], this.lexical = [], this.functions = [];
};
pp$3.enterScope = function(flags) {
  this.scopeStack.push(new Scope(flags));
};
pp$3.exitScope = function() {
  this.scopeStack.pop();
};
pp$3.treatFunctionsAsVarInScope = function(scope) {
  return scope.flags & SCOPE_FUNCTION || !this.inModule && scope.flags & SCOPE_TOP;
};
pp$3.declareName = function(name, bindingType, pos) {
  var redeclared = !1;
  if (bindingType === BIND_LEXICAL) {
    var scope = this.currentScope();
    if (redeclared = scope.lexical.indexOf(name) > -1 || scope.functions.indexOf(name) > -1 || scope.var.indexOf(name) > -1, scope.lexical.push(name), this.inModule && scope.flags & SCOPE_TOP)
      delete this.undefinedExports[name];
  } else if (bindingType === BIND_SIMPLE_CATCH) {
    var scope$1 = this.currentScope();
    scope$1.lexical.push(name);
  } else if (bindingType === BIND_FUNCTION) {
    var scope$2 = this.currentScope();
    if (this.treatFunctionsAsVar)
      redeclared = scope$2.lexical.indexOf(name) > -1;
    else
      redeclared = scope$2.lexical.indexOf(name) > -1 || scope$2.var.indexOf(name) > -1;
    scope$2.functions.push(name);
  } else
    for (var i = this.scopeStack.length - 1;i >= 0; --i) {
      var scope$3 = this.scopeStack[i];
      if (scope$3.lexical.indexOf(name) > -1 && !(scope$3.flags & SCOPE_SIMPLE_CATCH && scope$3.lexical[0] === name) || !this.treatFunctionsAsVarInScope(scope$3) && scope$3.functions.indexOf(name) > -1) {
        redeclared = !0;
        break;
      }
      if (scope$3.var.push(name), this.inModule && scope$3.flags & SCOPE_TOP)
        delete this.undefinedExports[name];
      if (scope$3.flags & SCOPE_VAR)
        break;
    }
  if (redeclared)
    this.raiseRecoverable(pos, "Identifier '" + name + "' has already been declared");
};
pp$3.checkLocalExport = function(id) {
  if (this.scopeStack[0].lexical.indexOf(id.name) === -1 && this.scopeStack[0].var.indexOf(id.name) === -1)
    this.undefinedExports[id.name] = id;
};
pp$3.currentScope = function() {
  return this.scopeStack[this.scopeStack.length - 1];
};
pp$3.currentVarScope = function() {
  for (var i = this.scopeStack.length - 1;; i--) {
    var scope = this.scopeStack[i];
    if (scope.flags & (SCOPE_VAR | SCOPE_CLASS_FIELD_INIT | SCOPE_CLASS_STATIC_BLOCK))
      return scope;
  }
};
pp$3.currentThisScope = function() {
  for (var i = this.scopeStack.length - 1;; i--) {
    var scope = this.scopeStack[i];
    if (scope.flags & (SCOPE_VAR | SCOPE_CLASS_FIELD_INIT | SCOPE_CLASS_STATIC_BLOCK) && !(scope.flags & SCOPE_ARROW))
      return scope;
  }
};
var Node = function(parser, pos, loc) {
  if (this.type = "", this.start = pos, this.end = 0, parser.options.locations)
    this.loc = new SourceLocation(parser, loc);
  if (parser.options.directSourceFile)
    this.sourceFile = parser.options.directSourceFile;
  if (parser.options.ranges)
    this.range = [pos, 0];
}, pp$2 = Parser.prototype;
pp$2.startNode = function() {
  return new Node(this, this.start, this.startLoc);
};
pp$2.startNodeAt = function(pos, loc) {
  return new Node(this, pos, loc);
};
function finishNodeAt(node, type, pos, loc) {
  if (node.type = type, node.end = pos, this.options.locations)
    node.loc.end = loc;
  if (this.options.ranges)
    node.range[1] = pos;
  return node;
}
pp$2.finishNode = function(node, type) {
  return finishNodeAt.call(this, node, type, this.lastTokEnd, this.lastTokEndLoc);
};
pp$2.finishNodeAt = function(node, type, pos, loc) {
  return finishNodeAt.call(this, node, type, pos, loc);
};
pp$2.copyNode = function(node) {
  var newNode = new Node(this, node.start, this.startLoc);
  for (var prop in node)
    newNode[prop] = node[prop];
  return newNode;
};
var scriptValuesAddedInUnicode = "Berf Beria_Erfe Gara Garay Gukh Gurung_Khema Hrkt Katakana_Or_Hiragana Kawi Kirat_Rai Krai Nag_Mundari Nagm Ol_Onal Onao Sidetic Sidt Sunu Sunuwar Tai_Yo Tayo Todhri Todr Tolong_Siki Tols Tulu_Tigalari Tutg Unknown Zzzz", ecma9BinaryProperties = "ASCII ASCII_Hex_Digit AHex Alphabetic Alpha Any Assigned Bidi_Control Bidi_C Bidi_Mirrored Bidi_M Case_Ignorable CI Cased Changes_When_Casefolded CWCF Changes_When_Casemapped CWCM Changes_When_Lowercased CWL Changes_When_NFKC_Casefolded CWKCF Changes_When_Titlecased CWT Changes_When_Uppercased CWU Dash Default_Ignorable_Code_Point DI Deprecated Dep Diacritic Dia Emoji Emoji_Component Emoji_Modifier Emoji_Modifier_Base Emoji_Presentation Extender Ext Grapheme_Base Gr_Base Grapheme_Extend Gr_Ext Hex_Digit Hex IDS_Binary_Operator IDSB IDS_Trinary_Operator IDST ID_Continue IDC ID_Start IDS Ideographic Ideo Join_Control Join_C Logical_Order_Exception LOE Lowercase Lower Math Noncharacter_Code_Point NChar Pattern_Syntax Pat_Syn Pattern_White_Space Pat_WS Quotation_Mark QMark Radical Regional_Indicator RI Sentence_Terminal STerm Soft_Dotted SD Terminal_Punctuation Term Unified_Ideograph UIdeo Uppercase Upper Variation_Selector VS White_Space space XID_Continue XIDC XID_Start XIDS", ecma10BinaryProperties = ecma9BinaryProperties + " Extended_Pictographic", ecma11BinaryProperties = ecma10BinaryProperties, ecma12BinaryProperties = ecma11BinaryProperties + " EBase EComp EMod EPres ExtPict", ecma13BinaryProperties = ecma12BinaryProperties, ecma14BinaryProperties = ecma13BinaryProperties, unicodeBinaryProperties = {
  9: ecma9BinaryProperties,
  10: ecma10BinaryProperties,
  11: ecma11BinaryProperties,
  12: ecma12BinaryProperties,
  13: ecma13BinaryProperties,
  14: ecma14BinaryProperties
}, ecma14BinaryPropertiesOfStrings = "Basic_Emoji Emoji_Keycap_Sequence RGI_Emoji_Modifier_Sequence RGI_Emoji_Flag_Sequence RGI_Emoji_Tag_Sequence RGI_Emoji_ZWJ_Sequence RGI_Emoji", unicodeBinaryPropertiesOfStrings = {
  9: "",
  10: "",
  11: "",
  12: "",
  13: "",
  14: ecma14BinaryPropertiesOfStrings
}, unicodeGeneralCategoryValues = "Cased_Letter LC Close_Punctuation Pe Connector_Punctuation Pc Control Cc cntrl Currency_Symbol Sc Dash_Punctuation Pd Decimal_Number Nd digit Enclosing_Mark Me Final_Punctuation Pf Format Cf Initial_Punctuation Pi Letter L Letter_Number Nl Line_Separator Zl Lowercase_Letter Ll Mark M Combining_Mark Math_Symbol Sm Modifier_Letter Lm Modifier_Symbol Sk Nonspacing_Mark Mn Number N Open_Punctuation Ps Other C Other_Letter Lo Other_Number No Other_Punctuation Po Other_Symbol So Paragraph_Separator Zp Private_Use Co Punctuation P punct Separator Z Space_Separator Zs Spacing_Mark Mc Surrogate Cs Symbol S Titlecase_Letter Lt Unassigned Cn Uppercase_Letter Lu", ecma9ScriptValues = "Adlam Adlm Ahom Anatolian_Hieroglyphs Hluw Arabic Arab Armenian Armn Avestan Avst Balinese Bali Bamum Bamu Bassa_Vah Bass Batak Batk Bengali Beng Bhaiksuki Bhks Bopomofo Bopo Brahmi Brah Braille Brai Buginese Bugi Buhid Buhd Canadian_Aboriginal Cans Carian Cari Caucasian_Albanian Aghb Chakma Cakm Cham Cham Cherokee Cher Common Zyyy Coptic Copt Qaac Cuneiform Xsux Cypriot Cprt Cyrillic Cyrl Deseret Dsrt Devanagari Deva Duployan Dupl Egyptian_Hieroglyphs Egyp Elbasan Elba Ethiopic Ethi Georgian Geor Glagolitic Glag Gothic Goth Grantha Gran Greek Grek Gujarati Gujr Gurmukhi Guru Han Hani Hangul Hang Hanunoo Hano Hatran Hatr Hebrew Hebr Hiragana Hira Imperial_Aramaic Armi Inherited Zinh Qaai Inscriptional_Pahlavi Phli Inscriptional_Parthian Prti Javanese Java Kaithi Kthi Kannada Knda Katakana Kana Kayah_Li Kali Kharoshthi Khar Khmer Khmr Khojki Khoj Khudawadi Sind Lao Laoo Latin Latn Lepcha Lepc Limbu Limb Linear_A Lina Linear_B Linb Lisu Lisu Lycian Lyci Lydian Lydi Mahajani Mahj Malayalam Mlym Mandaic Mand Manichaean Mani Marchen Marc Masaram_Gondi Gonm Meetei_Mayek Mtei Mende_Kikakui Mend Meroitic_Cursive Merc Meroitic_Hieroglyphs Mero Miao Plrd Modi Mongolian Mong Mro Mroo Multani Mult Myanmar Mymr Nabataean Nbat New_Tai_Lue Talu Newa Newa Nko Nkoo Nushu Nshu Ogham Ogam Ol_Chiki Olck Old_Hungarian Hung Old_Italic Ital Old_North_Arabian Narb Old_Permic Perm Old_Persian Xpeo Old_South_Arabian Sarb Old_Turkic Orkh Oriya Orya Osage Osge Osmanya Osma Pahawh_Hmong Hmng Palmyrene Palm Pau_Cin_Hau Pauc Phags_Pa Phag Phoenician Phnx Psalter_Pahlavi Phlp Rejang Rjng Runic Runr Samaritan Samr Saurashtra Saur Sharada Shrd Shavian Shaw Siddham Sidd SignWriting Sgnw Sinhala Sinh Sora_Sompeng Sora Soyombo Soyo Sundanese Sund Syloti_Nagri Sylo Syriac Syrc Tagalog Tglg Tagbanwa Tagb Tai_Le Tale Tai_Tham Lana Tai_Viet Tavt Takri Takr Tamil Taml Tangut Tang Telugu Telu Thaana Thaa Thai Thai Tibetan Tibt Tifinagh Tfng Tirhuta Tirh Ugaritic Ugar Vai Vaii Warang_Citi Wara Yi Yiii Zanabazar_Square Zanb", ecma10ScriptValues = ecma9ScriptValues + " Dogra Dogr Gunjala_Gondi Gong Hanifi_Rohingya Rohg Makasar Maka Medefaidrin Medf Old_Sogdian Sogo Sogdian Sogd", ecma11ScriptValues = ecma10ScriptValues + " Elymaic Elym Nandinagari Nand Nyiakeng_Puachue_Hmong Hmnp Wancho Wcho", ecma12ScriptValues = ecma11ScriptValues + " Chorasmian Chrs Diak Dives_Akuru Khitan_Small_Script Kits Yezi Yezidi", ecma13ScriptValues = ecma12ScriptValues + " Cypro_Minoan Cpmn Old_Uyghur Ougr Tangsa Tnsa Toto Vithkuqi Vith", ecma14ScriptValues = ecma13ScriptValues + " " + scriptValuesAddedInUnicode, unicodeScriptValues = {
  9: ecma9ScriptValues,
  10: ecma10ScriptValues,
  11: ecma11ScriptValues,
  12: ecma12ScriptValues,
  13: ecma13ScriptValues,
  14: ecma14ScriptValues
}, data = {};
function buildUnicodeData(ecmaVersion) {
  var d = data[ecmaVersion] = {
    binary: wordsRegexp(unicodeBinaryProperties[ecmaVersion] + " " + unicodeGeneralCategoryValues),
    binaryOfStrings: wordsRegexp(unicodeBinaryPropertiesOfStrings[ecmaVersion]),
    nonBinary: {
      General_Category: wordsRegexp(unicodeGeneralCategoryValues),
      Script: wordsRegexp(unicodeScriptValues[ecmaVersion])
    }
  };
  d.nonBinary.Script_Extensions = d.nonBinary.Script, d.nonBinary.gc = d.nonBinary.General_Category, d.nonBinary.sc = d.nonBinary.Script, d.nonBinary.scx = d.nonBinary.Script_Extensions;
}
for (i = 0, list = [9, 10, 11, 12, 13, 14];i < list.length; i += 1)
  ecmaVersion = list[i], buildUnicodeData(ecmaVersion);
var ecmaVersion, i, list, pp$1 = Parser.prototype, BranchID = function(parent, base) {
  this.parent = parent, this.mark = null;
};
BranchID.prototype.separatedFrom = function(alt) {
  for (var mark = this;mark; mark = mark.parent)
    mark.mark = this;
  for (var scan = alt;scan; scan = scan.parent)
    if (scan.mark === this)
      return scan !== alt && scan !== this;
  return alt !== this;
};
var RegExpValidationState = function(parser) {
  this.parser = parser, this.validFlags = "gim" + (parser.options.ecmaVersion >= 6 ? "uy" : "") + (parser.options.ecmaVersion >= 9 ? "s" : "") + (parser.options.ecmaVersion >= 13 ? "d" : "") + (parser.options.ecmaVersion >= 15 ? "v" : ""), this.unicodeProperties = data[parser.options.ecmaVersion >= 14 ? 14 : parser.options.ecmaVersion], this.source = "", this.flags = "", this.start = 0, this.switchU = !1, this.switchV = !1, this.switchN = !1, this.pos = 0, this.lastIntValue = 0, this.lastStringValue = "", this.lastAssertionIsQuantifiable = !1, this.numCapturingParens = 0, this.maxBackReference = 0, this.groupNames = Object.create(null), this.backReferenceNames = [], this.branchID = null;
};
RegExpValidationState.prototype.reset = function(start, pattern, flags) {
  var unicodeSets = flags.indexOf("v") !== -1, unicode = flags.indexOf("u") !== -1;
  if (this.start = start | 0, this.source = pattern + "", this.flags = flags, unicodeSets && this.parser.options.ecmaVersion >= 15)
    this.switchU = !0, this.switchV = !0, this.switchN = !0;
  else
    this.switchU = unicode && this.parser.options.ecmaVersion >= 6, this.switchV = !1, this.switchN = unicode && this.parser.options.ecmaVersion >= 9;
};
RegExpValidationState.prototype.raise = function(message) {
  this.parser.raiseRecoverable(this.start, "Invalid regular expression: /" + this.source + "/: " + message);
};
RegExpValidationState.prototype.at = function(i, forceU) {
  if (forceU === void 0)
    forceU = !1;
  var s = this.source, l = s.length;
  if (i >= l)
    return -1;
  var c = s.charCodeAt(i);
  if (!(forceU || this.switchU) || c <= 55295 || c >= 57344 || i + 1 >= l)
    return c;
  var next = s.charCodeAt(i + 1);
  return next >= 56320 && next <= 57343 ? (c << 10) + next - 56613888 : c;
};
RegExpValidationState.prototype.nextIndex = function(i, forceU) {
  if (forceU === void 0)
    forceU = !1;
  var s = this.source, l = s.length;
  if (i >= l)
    return l;
  var c = s.charCodeAt(i), next;
  if (!(forceU || this.switchU) || c <= 55295 || c >= 57344 || i + 1 >= l || (next = s.charCodeAt(i + 1)) < 56320 || next > 57343)
    return i + 1;
  return i + 2;
};
RegExpValidationState.prototype.current = function(forceU) {
  if (forceU === void 0)
    forceU = !1;
  return this.at(this.pos, forceU);
};
RegExpValidationState.prototype.lookahead = function(forceU) {
  if (forceU === void 0)
    forceU = !1;
  return this.at(this.nextIndex(this.pos, forceU), forceU);
};
RegExpValidationState.prototype.advance = function(forceU) {
  if (forceU === void 0)
    forceU = !1;
  this.pos = this.nextIndex(this.pos, forceU);
};
RegExpValidationState.prototype.eat = function(ch, forceU) {
  if (forceU === void 0)
    forceU = !1;
  if (this.current(forceU) === ch)
    return this.advance(forceU), !0;
  return !1;
};
RegExpValidationState.prototype.eatChars = function(chs, forceU) {
  if (forceU === void 0)
    forceU = !1;
  var pos = this.pos;
  for (var i = 0, list = chs;i < list.length; i += 1) {
    var ch = list[i], current = this.at(pos, forceU);
    if (current === -1 || current !== ch)
      return !1;
    pos = this.nextIndex(pos, forceU);
  }
  return this.pos = pos, !0;
};
pp$1.validateRegExpFlags = function(state) {
  var { validFlags, flags } = state, u = !1, v = !1;
  for (var i = 0;i < flags.length; i++) {
    var flag = flags.charAt(i);
    if (validFlags.indexOf(flag) === -1)
      this.raise(state.start, "Invalid regular expression flag");
    if (flags.indexOf(flag, i + 1) > -1)
      this.raise(state.start, "Duplicate regular expression flag");
    if (flag === "u")
      u = !0;
    if (flag === "v")
      v = !0;
  }
  if (this.options.ecmaVersion >= 15 && u && v)
    this.raise(state.start, "Invalid regular expression flag");
};
function hasProp(obj) {
  for (var _ in obj)
    return !0;
  return !1;
}
pp$1.validateRegExpPattern = function(state) {
  if (this.regexp_pattern(state), !state.switchN && this.options.ecmaVersion >= 9 && hasProp(state.groupNames))
    state.switchN = !0, this.regexp_pattern(state);
};
pp$1.regexp_pattern = function(state) {
  if (state.pos = 0, state.lastIntValue = 0, state.lastStringValue = "", state.lastAssertionIsQuantifiable = !1, state.numCapturingParens = 0, state.maxBackReference = 0, state.groupNames = Object.create(null), state.backReferenceNames.length = 0, state.branchID = null, this.regexp_disjunction(state), state.pos !== state.source.length) {
    if (state.eat(41))
      state.raise("Unmatched ')'");
    if (state.eat(93) || state.eat(125))
      state.raise("Lone quantifier brackets");
  }
  if (state.maxBackReference > state.numCapturingParens)
    state.raise("Invalid escape");
  for (var i = 0, list = state.backReferenceNames;i < list.length; i += 1) {
    var name = list[i];
    if (!state.groupNames[name])
      state.raise("Invalid named capture referenced");
  }
};
pp$1.regexp_disjunction = function(state) {
  var trackDisjunction = this.options.ecmaVersion >= 16;
  if (trackDisjunction)
    state.branchID = new BranchID(state.branchID);
  this.regexp_alternative(state);
  while (state.eat(124)) {
    if (trackDisjunction)
      state.branchID = new BranchID(state.branchID.parent);
    this.regexp_alternative(state);
  }
  if (trackDisjunction)
    state.branchID = state.branchID.parent;
  if (this.regexp_eatQuantifier(state, !0))
    state.raise("Nothing to repeat");
  if (state.eat(123))
    state.raise("Lone quantifier brackets");
};
pp$1.regexp_alternative = function(state) {
  while (state.pos < state.source.length && this.regexp_eatTerm(state))
    ;
};
pp$1.regexp_eatTerm = function(state) {
  if (this.regexp_eatAssertion(state)) {
    if (state.lastAssertionIsQuantifiable && this.regexp_eatQuantifier(state)) {
      if (state.switchU)
        state.raise("Invalid quantifier");
    }
    return !0;
  }
  if (state.switchU ? this.regexp_eatAtom(state) : this.regexp_eatExtendedAtom(state))
    return this.regexp_eatQuantifier(state), !0;
  return !1;
};
pp$1.regexp_eatAssertion = function(state) {
  var start = state.pos;
  if (state.lastAssertionIsQuantifiable = !1, state.eat(94) || state.eat(36))
    return !0;
  if (state.eat(92)) {
    if (state.eat(66) || state.eat(98))
      return !0;
    state.pos = start;
  }
  if (state.eat(40) && state.eat(63)) {
    var lookbehind = !1;
    if (this.options.ecmaVersion >= 9)
      lookbehind = state.eat(60);
    if (state.eat(61) || state.eat(33)) {
      if (this.regexp_disjunction(state), !state.eat(41))
        state.raise("Unterminated group");
      return state.lastAssertionIsQuantifiable = !lookbehind, !0;
    }
  }
  return state.pos = start, !1;
};
pp$1.regexp_eatQuantifier = function(state, noError) {
  if (noError === void 0)
    noError = !1;
  if (this.regexp_eatQuantifierPrefix(state, noError))
    return state.eat(63), !0;
  return !1;
};
pp$1.regexp_eatQuantifierPrefix = function(state, noError) {
  return state.eat(42) || state.eat(43) || state.eat(63) || this.regexp_eatBracedQuantifier(state, noError);
};
pp$1.regexp_eatBracedQuantifier = function(state, noError) {
  var start = state.pos;
  if (state.eat(123)) {
    var min = 0, max = -1;
    if (this.regexp_eatDecimalDigits(state)) {
      if (min = state.lastIntValue, state.eat(44) && this.regexp_eatDecimalDigits(state))
        max = state.lastIntValue;
      if (state.eat(125)) {
        if (max !== -1 && max < min && !noError)
          state.raise("numbers out of order in {} quantifier");
        return !0;
      }
    }
    if (state.switchU && !noError)
      state.raise("Incomplete quantifier");
    state.pos = start;
  }
  return !1;
};
pp$1.regexp_eatAtom = function(state) {
  return this.regexp_eatPatternCharacters(state) || state.eat(46) || this.regexp_eatReverseSolidusAtomEscape(state) || this.regexp_eatCharacterClass(state) || this.regexp_eatUncapturingGroup(state) || this.regexp_eatCapturingGroup(state);
};
pp$1.regexp_eatReverseSolidusAtomEscape = function(state) {
  var start = state.pos;
  if (state.eat(92)) {
    if (this.regexp_eatAtomEscape(state))
      return !0;
    state.pos = start;
  }
  return !1;
};
pp$1.regexp_eatUncapturingGroup = function(state) {
  var start = state.pos;
  if (state.eat(40)) {
    if (state.eat(63)) {
      if (this.options.ecmaVersion >= 16) {
        var addModifiers = this.regexp_eatModifiers(state), hasHyphen = state.eat(45);
        if (addModifiers || hasHyphen) {
          for (var i = 0;i < addModifiers.length; i++) {
            var modifier = addModifiers.charAt(i);
            if (addModifiers.indexOf(modifier, i + 1) > -1)
              state.raise("Duplicate regular expression modifiers");
          }
          if (hasHyphen) {
            var removeModifiers = this.regexp_eatModifiers(state);
            if (!addModifiers && !removeModifiers && state.current() === 58)
              state.raise("Invalid regular expression modifiers");
            for (var i$1 = 0;i$1 < removeModifiers.length; i$1++) {
              var modifier$1 = removeModifiers.charAt(i$1);
              if (removeModifiers.indexOf(modifier$1, i$1 + 1) > -1 || addModifiers.indexOf(modifier$1) > -1)
                state.raise("Duplicate regular expression modifiers");
            }
          }
        }
      }
      if (state.eat(58)) {
        if (this.regexp_disjunction(state), state.eat(41))
          return !0;
        state.raise("Unterminated group");
      }
    }
    state.pos = start;
  }
  return !1;
};
pp$1.regexp_eatCapturingGroup = function(state) {
  if (state.eat(40)) {
    if (this.options.ecmaVersion >= 9)
      this.regexp_groupSpecifier(state);
    else if (state.current() === 63)
      state.raise("Invalid group");
    if (this.regexp_disjunction(state), state.eat(41))
      return state.numCapturingParens += 1, !0;
    state.raise("Unterminated group");
  }
  return !1;
};
pp$1.regexp_eatModifiers = function(state) {
  var modifiers = "", ch = 0;
  while ((ch = state.current()) !== -1 && isRegularExpressionModifier(ch))
    modifiers += codePointToString(ch), state.advance();
  return modifiers;
};
function isRegularExpressionModifier(ch) {
  return ch === 105 || ch === 109 || ch === 115;
}
pp$1.regexp_eatExtendedAtom = function(state) {
  return state.eat(46) || this.regexp_eatReverseSolidusAtomEscape(state) || this.regexp_eatCharacterClass(state) || this.regexp_eatUncapturingGroup(state) || this.regexp_eatCapturingGroup(state) || this.regexp_eatInvalidBracedQuantifier(state) || this.regexp_eatExtendedPatternCharacter(state);
};
pp$1.regexp_eatInvalidBracedQuantifier = function(state) {
  if (this.regexp_eatBracedQuantifier(state, !0))
    state.raise("Nothing to repeat");
  return !1;
};
pp$1.regexp_eatSyntaxCharacter = function(state) {
  var ch = state.current();
  if (isSyntaxCharacter(ch))
    return state.lastIntValue = ch, state.advance(), !0;
  return !1;
};
function isSyntaxCharacter(ch) {
  return ch === 36 || ch >= 40 && ch <= 43 || ch === 46 || ch === 63 || ch >= 91 && ch <= 94 || ch >= 123 && ch <= 125;
}
pp$1.regexp_eatPatternCharacters = function(state) {
  var start = state.pos, ch = 0;
  while ((ch = state.current()) !== -1 && !isSyntaxCharacter(ch))
    state.advance();
  return state.pos !== start;
};
pp$1.regexp_eatExtendedPatternCharacter = function(state) {
  var ch = state.current();
  if (ch !== -1 && ch !== 36 && !(ch >= 40 && ch <= 43) && ch !== 46 && ch !== 63 && ch !== 91 && ch !== 94 && ch !== 124)
    return state.advance(), !0;
  return !1;
};
pp$1.regexp_groupSpecifier = function(state) {
  if (state.eat(63)) {
    if (!this.regexp_eatGroupName(state))
      state.raise("Invalid group");
    var trackDisjunction = this.options.ecmaVersion >= 16, known = state.groupNames[state.lastStringValue];
    if (known)
      if (trackDisjunction)
        for (var i = 0, list = known;i < list.length; i += 1) {
          var altID = list[i];
          if (!altID.separatedFrom(state.branchID))
            state.raise("Duplicate capture group name");
        }
      else
        state.raise("Duplicate capture group name");
    if (trackDisjunction)
      (known || (state.groupNames[state.lastStringValue] = [])).push(state.branchID);
    else
      state.groupNames[state.lastStringValue] = !0;
  }
};
pp$1.regexp_eatGroupName = function(state) {
  if (state.lastStringValue = "", state.eat(60)) {
    if (this.regexp_eatRegExpIdentifierName(state) && state.eat(62))
      return !0;
    state.raise("Invalid capture group name");
  }
  return !1;
};
pp$1.regexp_eatRegExpIdentifierName = function(state) {
  if (state.lastStringValue = "", this.regexp_eatRegExpIdentifierStart(state)) {
    state.lastStringValue += codePointToString(state.lastIntValue);
    while (this.regexp_eatRegExpIdentifierPart(state))
      state.lastStringValue += codePointToString(state.lastIntValue);
    return !0;
  }
  return !1;
};
pp$1.regexp_eatRegExpIdentifierStart = function(state) {
  var start = state.pos, forceU = this.options.ecmaVersion >= 11, ch = state.current(forceU);
  if (state.advance(forceU), ch === 92 && this.regexp_eatRegExpUnicodeEscapeSequence(state, forceU))
    ch = state.lastIntValue;
  if (isRegExpIdentifierStart(ch))
    return state.lastIntValue = ch, !0;
  return state.pos = start, !1;
};
function isRegExpIdentifierStart(ch) {
  return isIdentifierStart(ch, !0) || ch === 36 || ch === 95;
}
pp$1.regexp_eatRegExpIdentifierPart = function(state) {
  var start = state.pos, forceU = this.options.ecmaVersion >= 11, ch = state.current(forceU);
  if (state.advance(forceU), ch === 92 && this.regexp_eatRegExpUnicodeEscapeSequence(state, forceU))
    ch = state.lastIntValue;
  if (isRegExpIdentifierPart(ch))
    return state.lastIntValue = ch, !0;
  return state.pos = start, !1;
};
function isRegExpIdentifierPart(ch) {
  return isIdentifierChar(ch, !0) || ch === 36 || ch === 95 || ch === 8204 || ch === 8205;
}
pp$1.regexp_eatAtomEscape = function(state) {
  if (this.regexp_eatBackReference(state) || this.regexp_eatCharacterClassEscape(state) || this.regexp_eatCharacterEscape(state) || state.switchN && this.regexp_eatKGroupName(state))
    return !0;
  if (state.switchU) {
    if (state.current() === 99)
      state.raise("Invalid unicode escape");
    state.raise("Invalid escape");
  }
  return !1;
};
pp$1.regexp_eatBackReference = function(state) {
  var start = state.pos;
  if (this.regexp_eatDecimalEscape(state)) {
    var n = state.lastIntValue;
    if (state.switchU) {
      if (n > state.maxBackReference)
        state.maxBackReference = n;
      return !0;
    }
    if (n <= state.numCapturingParens)
      return !0;
    state.pos = start;
  }
  return !1;
};
pp$1.regexp_eatKGroupName = function(state) {
  if (state.eat(107)) {
    if (this.regexp_eatGroupName(state))
      return state.backReferenceNames.push(state.lastStringValue), !0;
    state.raise("Invalid named reference");
  }
  return !1;
};
pp$1.regexp_eatCharacterEscape = function(state) {
  return this.regexp_eatControlEscape(state) || this.regexp_eatCControlLetter(state) || this.regexp_eatZero(state) || this.regexp_eatHexEscapeSequence(state) || this.regexp_eatRegExpUnicodeEscapeSequence(state, !1) || !state.switchU && this.regexp_eatLegacyOctalEscapeSequence(state) || this.regexp_eatIdentityEscape(state);
};
pp$1.regexp_eatCControlLetter = function(state) {
  var start = state.pos;
  if (state.eat(99)) {
    if (this.regexp_eatControlLetter(state))
      return !0;
    state.pos = start;
  }
  return !1;
};
pp$1.regexp_eatZero = function(state) {
  if (state.current() === 48 && !isDecimalDigit(state.lookahead()))
    return state.lastIntValue = 0, state.advance(), !0;
  return !1;
};
pp$1.regexp_eatControlEscape = function(state) {
  var ch = state.current();
  if (ch === 116)
    return state.lastIntValue = 9, state.advance(), !0;
  if (ch === 110)
    return state.lastIntValue = 10, state.advance(), !0;
  if (ch === 118)
    return state.lastIntValue = 11, state.advance(), !0;
  if (ch === 102)
    return state.lastIntValue = 12, state.advance(), !0;
  if (ch === 114)
    return state.lastIntValue = 13, state.advance(), !0;
  return !1;
};
pp$1.regexp_eatControlLetter = function(state) {
  var ch = state.current();
  if (isControlLetter(ch))
    return state.lastIntValue = ch % 32, state.advance(), !0;
  return !1;
};
function isControlLetter(ch) {
  return ch >= 65 && ch <= 90 || ch >= 97 && ch <= 122;
}
pp$1.regexp_eatRegExpUnicodeEscapeSequence = function(state, forceU) {
  if (forceU === void 0)
    forceU = !1;
  var start = state.pos, switchU = forceU || state.switchU;
  if (state.eat(117)) {
    if (this.regexp_eatFixedHexDigits(state, 4)) {
      var lead = state.lastIntValue;
      if (switchU && lead >= 55296 && lead <= 56319) {
        var leadSurrogateEnd = state.pos;
        if (state.eat(92) && state.eat(117) && this.regexp_eatFixedHexDigits(state, 4)) {
          var trail = state.lastIntValue;
          if (trail >= 56320 && trail <= 57343)
            return state.lastIntValue = (lead - 55296) * 1024 + (trail - 56320) + 65536, !0;
        }
        state.pos = leadSurrogateEnd, state.lastIntValue = lead;
      }
      return !0;
    }
    if (switchU && state.eat(123) && this.regexp_eatHexDigits(state) && state.eat(125) && isValidUnicode(state.lastIntValue))
      return !0;
    if (switchU)
      state.raise("Invalid unicode escape");
    state.pos = start;
  }
  return !1;
};
function isValidUnicode(ch) {
  return ch >= 0 && ch <= 1114111;
}
pp$1.regexp_eatIdentityEscape = function(state) {
  if (state.switchU) {
    if (this.regexp_eatSyntaxCharacter(state))
      return !0;
    if (state.eat(47))
      return state.lastIntValue = 47, !0;
    return !1;
  }
  var ch = state.current();
  if (ch !== 99 && (!state.switchN || ch !== 107))
    return state.lastIntValue = ch, state.advance(), !0;
  return !1;
};
pp$1.regexp_eatDecimalEscape = function(state) {
  state.lastIntValue = 0;
  var ch = state.current();
  if (ch >= 49 && ch <= 57) {
    do
      state.lastIntValue = 10 * state.lastIntValue + (ch - 48), state.advance();
    while ((ch = state.current()) >= 48 && ch <= 57);
    return !0;
  }
  return !1;
};
var CharSetNone = 0, CharSetOk = 1, CharSetString = 2;
pp$1.regexp_eatCharacterClassEscape = function(state) {
  var ch = state.current();
  if (isCharacterClassEscape(ch))
    return state.lastIntValue = -1, state.advance(), CharSetOk;
  var negate = !1;
  if (state.switchU && this.options.ecmaVersion >= 9 && ((negate = ch === 80) || ch === 112)) {
    state.lastIntValue = -1, state.advance();
    var result;
    if (state.eat(123) && (result = this.regexp_eatUnicodePropertyValueExpression(state)) && state.eat(125)) {
      if (negate && result === CharSetString)
        state.raise("Invalid property name");
      return result;
    }
    state.raise("Invalid property name");
  }
  return CharSetNone;
};
function isCharacterClassEscape(ch) {
  return ch === 100 || ch === 68 || ch === 115 || ch === 83 || ch === 119 || ch === 87;
}
pp$1.regexp_eatUnicodePropertyValueExpression = function(state) {
  var start = state.pos;
  if (this.regexp_eatUnicodePropertyName(state) && state.eat(61)) {
    var name = state.lastStringValue;
    if (this.regexp_eatUnicodePropertyValue(state)) {
      var value = state.lastStringValue;
      return this.regexp_validateUnicodePropertyNameAndValue(state, name, value), CharSetOk;
    }
  }
  if (state.pos = start, this.regexp_eatLoneUnicodePropertyNameOrValue(state)) {
    var nameOrValue = state.lastStringValue;
    return this.regexp_validateUnicodePropertyNameOrValue(state, nameOrValue);
  }
  return CharSetNone;
};
pp$1.regexp_validateUnicodePropertyNameAndValue = function(state, name, value) {
  if (!hasOwn(state.unicodeProperties.nonBinary, name))
    state.raise("Invalid property name");
  if (!state.unicodeProperties.nonBinary[name].test(value))
    state.raise("Invalid property value");
};
pp$1.regexp_validateUnicodePropertyNameOrValue = function(state, nameOrValue) {
  if (state.unicodeProperties.binary.test(nameOrValue))
    return CharSetOk;
  if (state.switchV && state.unicodeProperties.binaryOfStrings.test(nameOrValue))
    return CharSetString;
  state.raise("Invalid property name");
};
pp$1.regexp_eatUnicodePropertyName = function(state) {
  var ch = 0;
  state.lastStringValue = "";
  while (isUnicodePropertyNameCharacter(ch = state.current()))
    state.lastStringValue += codePointToString(ch), state.advance();
  return state.lastStringValue !== "";
};
function isUnicodePropertyNameCharacter(ch) {
  return isControlLetter(ch) || ch === 95;
}
pp$1.regexp_eatUnicodePropertyValue = function(state) {
  var ch = 0;
  state.lastStringValue = "";
  while (isUnicodePropertyValueCharacter(ch = state.current()))
    state.lastStringValue += codePointToString(ch), state.advance();
  return state.lastStringValue !== "";
};
function isUnicodePropertyValueCharacter(ch) {
  return isUnicodePropertyNameCharacter(ch) || isDecimalDigit(ch);
}
pp$1.regexp_eatLoneUnicodePropertyNameOrValue = function(state) {
  return this.regexp_eatUnicodePropertyValue(state);
};
pp$1.regexp_eatCharacterClass = function(state) {
  if (state.eat(91)) {
    var negate = state.eat(94), result = this.regexp_classContents(state);
    if (!state.eat(93))
      state.raise("Unterminated character class");
    if (negate && result === CharSetString)
      state.raise("Negated character class may contain strings");
    return !0;
  }
  return !1;
};
pp$1.regexp_classContents = function(state) {
  if (state.current() === 93)
    return CharSetOk;
  if (state.switchV)
    return this.regexp_classSetExpression(state);
  return this.regexp_nonEmptyClassRanges(state), CharSetOk;
};
pp$1.regexp_nonEmptyClassRanges = function(state) {
  while (this.regexp_eatClassAtom(state)) {
    var left = state.lastIntValue;
    if (state.eat(45) && this.regexp_eatClassAtom(state)) {
      var right = state.lastIntValue;
      if (state.switchU && (left === -1 || right === -1))
        state.raise("Invalid character class");
      if (left !== -1 && right !== -1 && left > right)
        state.raise("Range out of order in character class");
    }
  }
};
pp$1.regexp_eatClassAtom = function(state) {
  var start = state.pos;
  if (state.eat(92)) {
    if (this.regexp_eatClassEscape(state))
      return !0;
    if (state.switchU) {
      var ch$1 = state.current();
      if (ch$1 === 99 || isOctalDigit(ch$1))
        state.raise("Invalid class escape");
      state.raise("Invalid escape");
    }
    state.pos = start;
  }
  var ch = state.current();
  if (ch !== 93)
    return state.lastIntValue = ch, state.advance(), !0;
  return !1;
};
pp$1.regexp_eatClassEscape = function(state) {
  var start = state.pos;
  if (state.eat(98))
    return state.lastIntValue = 8, !0;
  if (state.switchU && state.eat(45))
    return state.lastIntValue = 45, !0;
  if (!state.switchU && state.eat(99)) {
    if (this.regexp_eatClassControlLetter(state))
      return !0;
    state.pos = start;
  }
  return this.regexp_eatCharacterClassEscape(state) || this.regexp_eatCharacterEscape(state);
};
pp$1.regexp_classSetExpression = function(state) {
  var result = CharSetOk, subResult;
  if (this.regexp_eatClassSetRange(state))
    ;
  else if (subResult = this.regexp_eatClassSetOperand(state)) {
    if (subResult === CharSetString)
      result = CharSetString;
    var start = state.pos;
    while (state.eatChars([38, 38])) {
      if (state.current() !== 38 && (subResult = this.regexp_eatClassSetOperand(state))) {
        if (subResult !== CharSetString)
          result = CharSetOk;
        continue;
      }
      state.raise("Invalid character in character class");
    }
    if (start !== state.pos)
      return result;
    while (state.eatChars([45, 45])) {
      if (this.regexp_eatClassSetOperand(state))
        continue;
      state.raise("Invalid character in character class");
    }
    if (start !== state.pos)
      return result;
  } else
    state.raise("Invalid character in character class");
  for (;; ) {
    if (this.regexp_eatClassSetRange(state))
      continue;
    if (subResult = this.regexp_eatClassSetOperand(state), !subResult)
      return result;
    if (subResult === CharSetString)
      result = CharSetString;
  }
};
pp$1.regexp_eatClassSetRange = function(state) {
  var start = state.pos;
  if (this.regexp_eatClassSetCharacter(state)) {
    var left = state.lastIntValue;
    if (state.eat(45) && this.regexp_eatClassSetCharacter(state)) {
      var right = state.lastIntValue;
      if (left !== -1 && right !== -1 && left > right)
        state.raise("Range out of order in character class");
      return !0;
    }
    state.pos = start;
  }
  return !1;
};
pp$1.regexp_eatClassSetOperand = function(state) {
  if (this.regexp_eatClassSetCharacter(state))
    return CharSetOk;
  return this.regexp_eatClassStringDisjunction(state) || this.regexp_eatNestedClass(state);
};
pp$1.regexp_eatNestedClass = function(state) {
  var start = state.pos;
  if (state.eat(91)) {
    var negate = state.eat(94), result = this.regexp_classContents(state);
    if (state.eat(93)) {
      if (negate && result === CharSetString)
        state.raise("Negated character class may contain strings");
      return result;
    }
    state.pos = start;
  }
  if (state.eat(92)) {
    var result$1 = this.regexp_eatCharacterClassEscape(state);
    if (result$1)
      return result$1;
    state.pos = start;
  }
  return null;
};
pp$1.regexp_eatClassStringDisjunction = function(state) {
  var start = state.pos;
  if (state.eatChars([92, 113])) {
    if (state.eat(123)) {
      var result = this.regexp_classStringDisjunctionContents(state);
      if (state.eat(125))
        return result;
    } else
      state.raise("Invalid escape");
    state.pos = start;
  }
  return null;
};
pp$1.regexp_classStringDisjunctionContents = function(state) {
  var result = this.regexp_classString(state);
  while (state.eat(124))
    if (this.regexp_classString(state) === CharSetString)
      result = CharSetString;
  return result;
};
pp$1.regexp_classString = function(state) {
  var count = 0;
  while (this.regexp_eatClassSetCharacter(state))
    count++;
  return count === 1 ? CharSetOk : CharSetString;
};
pp$1.regexp_eatClassSetCharacter = function(state) {
  var start = state.pos;
  if (state.eat(92)) {
    if (this.regexp_eatCharacterEscape(state) || this.regexp_eatClassSetReservedPunctuator(state))
      return !0;
    if (state.eat(98))
      return state.lastIntValue = 8, !0;
    return state.pos = start, !1;
  }
  var ch = state.current();
  if (ch < 0 || ch === state.lookahead() && isClassSetReservedDoublePunctuatorCharacter(ch))
    return !1;
  if (isClassSetSyntaxCharacter(ch))
    return !1;
  return state.advance(), state.lastIntValue = ch, !0;
};
function isClassSetReservedDoublePunctuatorCharacter(ch) {
  return ch === 33 || ch >= 35 && ch <= 38 || ch >= 42 && ch <= 44 || ch === 46 || ch >= 58 && ch <= 64 || ch === 94 || ch === 96 || ch === 126;
}
function isClassSetSyntaxCharacter(ch) {
  return ch === 40 || ch === 41 || ch === 45 || ch === 47 || ch >= 91 && ch <= 93 || ch >= 123 && ch <= 125;
}
pp$1.regexp_eatClassSetReservedPunctuator = function(state) {
  var ch = state.current();
  if (isClassSetReservedPunctuator(ch))
    return state.lastIntValue = ch, state.advance(), !0;
  return !1;
};
function isClassSetReservedPunctuator(ch) {
  return ch === 33 || ch === 35 || ch === 37 || ch === 38 || ch === 44 || ch === 45 || ch >= 58 && ch <= 62 || ch === 64 || ch === 96 || ch === 126;
}
pp$1.regexp_eatClassControlLetter = function(state) {
  var ch = state.current();
  if (isDecimalDigit(ch) || ch === 95)
    return state.lastIntValue = ch % 32, state.advance(), !0;
  return !1;
};
pp$1.regexp_eatHexEscapeSequence = function(state) {
  var start = state.pos;
  if (state.eat(120)) {
    if (this.regexp_eatFixedHexDigits(state, 2))
      return !0;
    if (state.switchU)
      state.raise("Invalid escape");
    state.pos = start;
  }
  return !1;
};
pp$1.regexp_eatDecimalDigits = function(state) {
  var start = state.pos, ch = 0;
  state.lastIntValue = 0;
  while (isDecimalDigit(ch = state.current()))
    state.lastIntValue = 10 * state.lastIntValue + (ch - 48), state.advance();
  return state.pos !== start;
};
function isDecimalDigit(ch) {
  return ch >= 48 && ch <= 57;
}
pp$1.regexp_eatHexDigits = function(state) {
  var start = state.pos, ch = 0;
  state.lastIntValue = 0;
  while (isHexDigit(ch = state.current()))
    state.lastIntValue = 16 * state.lastIntValue + hexToInt(ch), state.advance();
  return state.pos !== start;
};
function isHexDigit(ch) {
  return ch >= 48 && ch <= 57 || ch >= 65 && ch <= 70 || ch >= 97 && ch <= 102;
}
function hexToInt(ch) {
  if (ch >= 65 && ch <= 70)
    return 10 + (ch - 65);
  if (ch >= 97 && ch <= 102)
    return 10 + (ch - 97);
  return ch - 48;
}
pp$1.regexp_eatLegacyOctalEscapeSequence = function(state) {
  if (this.regexp_eatOctalDigit(state)) {
    var n1 = state.lastIntValue;
    if (this.regexp_eatOctalDigit(state)) {
      var n2 = state.lastIntValue;
      if (n1 <= 3 && this.regexp_eatOctalDigit(state))
        state.lastIntValue = n1 * 64 + n2 * 8 + state.lastIntValue;
      else
        state.lastIntValue = n1 * 8 + n2;
    } else
      state.lastIntValue = n1;
    return !0;
  }
  return !1;
};
pp$1.regexp_eatOctalDigit = function(state) {
  var ch = state.current();
  if (isOctalDigit(ch))
    return state.lastIntValue = ch - 48, state.advance(), !0;
  return state.lastIntValue = 0, !1;
};
function isOctalDigit(ch) {
  return ch >= 48 && ch <= 55;
}
pp$1.regexp_eatFixedHexDigits = function(state, length) {
  var start = state.pos;
  state.lastIntValue = 0;
  for (var i = 0;i < length; ++i) {
    var ch = state.current();
    if (!isHexDigit(ch))
      return state.pos = start, !1;
    state.lastIntValue = 16 * state.lastIntValue + hexToInt(ch), state.advance();
  }
  return !0;
};
var Token = function(p) {
  if (this.type = p.type, this.value = p.value, this.start = p.start, this.end = p.end, p.options.locations)
    this.loc = new SourceLocation(p, p.startLoc, p.endLoc);
  if (p.options.ranges)
    this.range = [p.start, p.end];
}, pp = Parser.prototype;
pp.next = function(ignoreEscapeSequenceInKeyword) {
  if (!ignoreEscapeSequenceInKeyword && this.type.keyword && this.containsEsc)
    this.raiseRecoverable(this.start, "Escape sequence in keyword " + this.type.keyword);
  if (this.options.onToken)
    this.options.onToken(new Token(this));
  this.lastTokEnd = this.end, this.lastTokStart = this.start, this.lastTokEndLoc = this.endLoc, this.lastTokStartLoc = this.startLoc, this.nextToken();
};
pp.getToken = function() {
  return this.next(), new Token(this);
};
if (typeof Symbol < "u")
  pp[Symbol.iterator] = function() {
    var this$1$1 = this;
    return {
      next: function() {
        var token = this$1$1.getToken();
        return {
          done: token.type === types$1.eof,
          value: token
        };
      }
    };
  };
pp.nextToken = function() {
  var curContext = this.curContext();
  if (!curContext || !curContext.preserveSpace)
    this.skipSpace();
  if (this.start = this.pos, this.options.locations)
    this.startLoc = this.curPosition();
  if (this.pos >= this.input.length)
    return this.finishToken(types$1.eof);
  if (curContext.override)
    return curContext.override(this);
  else
    this.readToken(this.fullCharCodeAtPos());
};
pp.readToken = function(code) {
  if (isIdentifierStart(code, this.options.ecmaVersion >= 6) || code === 92)
    return this.readWord();
  return this.getTokenFromCode(code);
};
pp.fullCharCodeAt = function(pos) {
  var code = this.input.charCodeAt(pos);
  if (code <= 55295 || code >= 56320)
    return code;
  var next = this.input.charCodeAt(pos + 1);
  return next <= 56319 || next >= 57344 ? code : (code << 10) + next - 56613888;
};
pp.fullCharCodeAtPos = function() {
  return this.fullCharCodeAt(this.pos);
};
pp.skipBlockComment = function() {
  var startLoc = this.options.onComment && this.curPosition(), start = this.pos, end = this.input.indexOf("*/", this.pos += 2);
  if (end === -1)
    this.raise(this.pos - 2, "Unterminated comment");
  if (this.pos = end + 2, this.options.locations)
    for (var nextBreak = void 0, pos = start;(nextBreak = nextLineBreak(this.input, pos, this.pos)) > -1; )
      ++this.curLine, pos = this.lineStart = nextBreak;
  if (this.options.onComment)
    this.options.onComment(!0, this.input.slice(start + 2, end), start, this.pos, startLoc, this.curPosition());
};
pp.skipLineComment = function(startSkip) {
  var start = this.pos, startLoc = this.options.onComment && this.curPosition(), ch = this.input.charCodeAt(this.pos += startSkip);
  while (this.pos < this.input.length && !isNewLine(ch))
    ch = this.input.charCodeAt(++this.pos);
  if (this.options.onComment)
    this.options.onComment(!1, this.input.slice(start + startSkip, this.pos), start, this.pos, startLoc, this.curPosition());
};
pp.skipSpace = function() {
  loop:
    while (this.pos < this.input.length) {
      var ch = this.input.charCodeAt(this.pos);
      switch (ch) {
        case 32:
        case 160:
          ++this.pos;
          break;
        case 13:
          if (this.input.charCodeAt(this.pos + 1) === 10)
            ++this.pos;
        case 10:
        case 8232:
        case 8233:
          if (++this.pos, this.options.locations)
            ++this.curLine, this.lineStart = this.pos;
          break;
        case 47:
          switch (this.input.charCodeAt(this.pos + 1)) {
            case 42:
              this.skipBlockComment();
              break;
            case 47:
              this.skipLineComment(2);
              break;
            default:
              break loop;
          }
          break;
        default:
          if (ch > 8 && ch < 14 || ch >= 5760 && nonASCIIwhitespace.test(String.fromCharCode(ch)))
            ++this.pos;
          else
            break loop;
      }
    }
};
pp.finishToken = function(type, val) {
  if (this.end = this.pos, this.options.locations)
    this.endLoc = this.curPosition();
  var prevType = this.type;
  this.type = type, this.value = val, this.updateContext(prevType);
};
pp.readToken_dot = function() {
  var next = this.input.charCodeAt(this.pos + 1);
  if (next >= 48 && next <= 57)
    return this.readNumber(!0);
  var next2 = this.input.charCodeAt(this.pos + 2);
  if (this.options.ecmaVersion >= 6 && next === 46 && next2 === 46)
    return this.pos += 3, this.finishToken(types$1.ellipsis);
  else
    return ++this.pos, this.finishToken(types$1.dot);
};
pp.readToken_slash = function() {
  var next = this.input.charCodeAt(this.pos + 1);
  if (this.exprAllowed)
    return ++this.pos, this.readRegexp();
  if (next === 61)
    return this.finishOp(types$1.assign, 2);
  return this.finishOp(types$1.slash, 1);
};
pp.readToken_mult_modulo_exp = function(code) {
  var next = this.input.charCodeAt(this.pos + 1), size = 1, tokentype = code === 42 ? types$1.star : types$1.modulo;
  if (this.options.ecmaVersion >= 7 && code === 42 && next === 42)
    ++size, tokentype = types$1.starstar, next = this.input.charCodeAt(this.pos + 2);
  if (next === 61)
    return this.finishOp(types$1.assign, size + 1);
  return this.finishOp(tokentype, size);
};
pp.readToken_pipe_amp = function(code) {
  var next = this.input.charCodeAt(this.pos + 1);
  if (next === code) {
    if (this.options.ecmaVersion >= 12) {
      var next2 = this.input.charCodeAt(this.pos + 2);
      if (next2 === 61)
        return this.finishOp(types$1.assign, 3);
    }
    return this.finishOp(code === 124 ? types$1.logicalOR : types$1.logicalAND, 2);
  }
  if (next === 61)
    return this.finishOp(types$1.assign, 2);
  return this.finishOp(code === 124 ? types$1.bitwiseOR : types$1.bitwiseAND, 1);
};
pp.readToken_caret = function() {
  var next = this.input.charCodeAt(this.pos + 1);
  if (next === 61)
    return this.finishOp(types$1.assign, 2);
  return this.finishOp(types$1.bitwiseXOR, 1);
};
pp.readToken_plus_min = function(code) {
  var next = this.input.charCodeAt(this.pos + 1);
  if (next === code) {
    if (next === 45 && !this.inModule && this.input.charCodeAt(this.pos + 2) === 62 && (this.lastTokEnd === 0 || lineBreak.test(this.input.slice(this.lastTokEnd, this.pos))))
      return this.skipLineComment(3), this.skipSpace(), this.nextToken();
    return this.finishOp(types$1.incDec, 2);
  }
  if (next === 61)
    return this.finishOp(types$1.assign, 2);
  return this.finishOp(types$1.plusMin, 1);
};
pp.readToken_lt_gt = function(code) {
  var next = this.input.charCodeAt(this.pos + 1), size = 1;
  if (next === code) {
    if (size = code === 62 && this.input.charCodeAt(this.pos + 2) === 62 ? 3 : 2, this.input.charCodeAt(this.pos + size) === 61)
      return this.finishOp(types$1.assign, size + 1);
    return this.finishOp(types$1.bitShift, size);
  }
  if (next === 33 && code === 60 && !this.inModule && this.input.charCodeAt(this.pos + 2) === 45 && this.input.charCodeAt(this.pos + 3) === 45)
    return this.skipLineComment(4), this.skipSpace(), this.nextToken();
  if (next === 61)
    size = 2;
  return this.finishOp(types$1.relational, size);
};
pp.readToken_eq_excl = function(code) {
  var next = this.input.charCodeAt(this.pos + 1);
  if (next === 61)
    return this.finishOp(types$1.equality, this.input.charCodeAt(this.pos + 2) === 61 ? 3 : 2);
  if (code === 61 && next === 62 && this.options.ecmaVersion >= 6)
    return this.pos += 2, this.finishToken(types$1.arrow);
  return this.finishOp(code === 61 ? types$1.eq : types$1.prefix, 1);
};
pp.readToken_question = function() {
  var ecmaVersion = this.options.ecmaVersion;
  if (ecmaVersion >= 11) {
    var next = this.input.charCodeAt(this.pos + 1);
    if (next === 46) {
      var next2 = this.input.charCodeAt(this.pos + 2);
      if (next2 < 48 || next2 > 57)
        return this.finishOp(types$1.questionDot, 2);
    }
    if (next === 63) {
      if (ecmaVersion >= 12) {
        var next2$1 = this.input.charCodeAt(this.pos + 2);
        if (next2$1 === 61)
          return this.finishOp(types$1.assign, 3);
      }
      return this.finishOp(types$1.coalesce, 2);
    }
  }
  return this.finishOp(types$1.question, 1);
};
pp.readToken_numberSign = function() {
  var ecmaVersion = this.options.ecmaVersion, code = 35;
  if (ecmaVersion >= 13 && this.pos < this.input.length - 1) {
    if (++this.pos, code = this.fullCharCodeAtPos(), isIdentifierStart(code, !0) || code === 92)
      return this.finishToken(types$1.privateId, this.readWord1());
  }
  this.raise(this.pos, "Unexpected character '" + codePointToString(code) + "'");
};
pp.getTokenFromCode = function(code) {
  switch (code) {
    case 46:
      return this.readToken_dot();
    case 40:
      return ++this.pos, this.finishToken(types$1.parenL);
    case 41:
      return ++this.pos, this.finishToken(types$1.parenR);
    case 59:
      return ++this.pos, this.finishToken(types$1.semi);
    case 44:
      return ++this.pos, this.finishToken(types$1.comma);
    case 91:
      return ++this.pos, this.finishToken(types$1.bracketL);
    case 93:
      return ++this.pos, this.finishToken(types$1.bracketR);
    case 123:
      return ++this.pos, this.finishToken(types$1.braceL);
    case 125:
      return ++this.pos, this.finishToken(types$1.braceR);
    case 58:
      return ++this.pos, this.finishToken(types$1.colon);
    case 96:
      if (this.options.ecmaVersion < 6)
        break;
      return ++this.pos, this.finishToken(types$1.backQuote);
    case 48:
      var next = this.input.charCodeAt(this.pos + 1);
      if (next === 120 || next === 88)
        return this.readRadixNumber(16);
      if (this.options.ecmaVersion >= 6) {
        if (next === 111 || next === 79)
          return this.readRadixNumber(8);
        if (next === 98 || next === 66)
          return this.readRadixNumber(2);
      }
    case 49:
    case 50:
    case 51:
    case 52:
    case 53:
    case 54:
    case 55:
    case 56:
    case 57:
      return this.readNumber(!1);
    case 34:
    case 39:
      return this.readString(code);
    case 47:
      return this.readToken_slash();
    case 37:
    case 42:
      return this.readToken_mult_modulo_exp(code);
    case 124:
    case 38:
      return this.readToken_pipe_amp(code);
    case 94:
      return this.readToken_caret();
    case 43:
    case 45:
      return this.readToken_plus_min(code);
    case 60:
    case 62:
      return this.readToken_lt_gt(code);
    case 61:
    case 33:
      return this.readToken_eq_excl(code);
    case 63:
      return this.readToken_question();
    case 126:
      return this.finishOp(types$1.prefix, 1);
    case 35:
      return this.readToken_numberSign();
  }
  this.raise(this.pos, "Unexpected character '" + codePointToString(code) + "'");
};
pp.finishOp = function(type, size) {
  var str = this.input.slice(this.pos, this.pos + size);
  return this.pos += size, this.finishToken(type, str);
};
pp.readRegexp = function() {
  var escaped, inClass, start = this.pos;
  for (;; ) {
    if (this.pos >= this.input.length)
      this.raise(start, "Unterminated regular expression");
    var ch = this.input.charAt(this.pos);
    if (lineBreak.test(ch))
      this.raise(start, "Unterminated regular expression");
    if (!escaped) {
      if (ch === "[")
        inClass = !0;
      else if (ch === "]" && inClass)
        inClass = !1;
      else if (ch === "/" && !inClass)
        break;
      escaped = ch === "\\";
    } else
      escaped = !1;
    ++this.pos;
  }
  var pattern = this.input.slice(start, this.pos);
  ++this.pos;
  var flagsStart = this.pos, flags = this.readWord1();
  if (this.containsEsc)
    this.unexpected(flagsStart);
  var state = this.regexpState || (this.regexpState = new RegExpValidationState(this));
  state.reset(start, pattern, flags), this.validateRegExpFlags(state), this.validateRegExpPattern(state);
  var value = null;
  try {
    value = new RegExp(pattern, flags);
  } catch (e) {}
  return this.finishToken(types$1.regexp, { pattern, flags, value });
};
pp.readInt = function(radix, len, maybeLegacyOctalNumericLiteral) {
  var allowSeparators = this.options.ecmaVersion >= 12 && len === void 0, isLegacyOctalNumericLiteral = maybeLegacyOctalNumericLiteral && this.input.charCodeAt(this.pos) === 48, start = this.pos, total = 0, lastCode = 0;
  for (var i = 0, e = len == null ? 1 / 0 : len;i < e; ++i, ++this.pos) {
    var code = this.input.charCodeAt(this.pos), val = void 0;
    if (allowSeparators && code === 95) {
      if (isLegacyOctalNumericLiteral)
        this.raiseRecoverable(this.pos, "Numeric separator is not allowed in legacy octal numeric literals");
      if (lastCode === 95)
        this.raiseRecoverable(this.pos, "Numeric separator must be exactly one underscore");
      if (i === 0)
        this.raiseRecoverable(this.pos, "Numeric separator is not allowed at the first of digits");
      lastCode = code;
      continue;
    }
    if (code >= 97)
      val = code - 97 + 10;
    else if (code >= 65)
      val = code - 65 + 10;
    else if (code >= 48 && code <= 57)
      val = code - 48;
    else
      val = 1 / 0;
    if (val >= radix)
      break;
    lastCode = code, total = total * radix + val;
  }
  if (allowSeparators && lastCode === 95)
    this.raiseRecoverable(this.pos - 1, "Numeric separator is not allowed at the last of digits");
  if (this.pos === start || len != null && this.pos - start !== len)
    return null;
  return total;
};
function stringToNumber(str, isLegacyOctalNumericLiteral) {
  if (isLegacyOctalNumericLiteral)
    return parseInt(str, 8);
  return parseFloat(str.replace(/_/g, ""));
}
function stringToBigInt(str) {
  if (typeof BigInt !== "function")
    return null;
  return BigInt(str.replace(/_/g, ""));
}
pp.readRadixNumber = function(radix) {
  var start = this.pos;
  this.pos += 2;
  var val = this.readInt(radix);
  if (val == null)
    this.raise(this.start + 2, "Expected number in radix " + radix);
  if (this.options.ecmaVersion >= 11 && this.input.charCodeAt(this.pos) === 110)
    val = stringToBigInt(this.input.slice(start, this.pos)), ++this.pos;
  else if (isIdentifierStart(this.fullCharCodeAtPos()))
    this.raise(this.pos, "Identifier directly after number");
  return this.finishToken(types$1.num, val);
};
pp.readNumber = function(startsWithDot) {
  var start = this.pos;
  if (!startsWithDot && this.readInt(10, void 0, !0) === null)
    this.raise(start, "Invalid number");
  var octal = this.pos - start >= 2 && this.input.charCodeAt(start) === 48;
  if (octal && this.strict)
    this.raise(start, "Invalid number");
  var next = this.input.charCodeAt(this.pos);
  if (!octal && !startsWithDot && this.options.ecmaVersion >= 11 && next === 110) {
    var val$1 = stringToBigInt(this.input.slice(start, this.pos));
    if (++this.pos, isIdentifierStart(this.fullCharCodeAtPos()))
      this.raise(this.pos, "Identifier directly after number");
    return this.finishToken(types$1.num, val$1);
  }
  if (octal && /[89]/.test(this.input.slice(start, this.pos)))
    octal = !1;
  if (next === 46 && !octal)
    ++this.pos, this.readInt(10), next = this.input.charCodeAt(this.pos);
  if ((next === 69 || next === 101) && !octal) {
    if (next = this.input.charCodeAt(++this.pos), next === 43 || next === 45)
      ++this.pos;
    if (this.readInt(10) === null)
      this.raise(start, "Invalid number");
  }
  if (isIdentifierStart(this.fullCharCodeAtPos()))
    this.raise(this.pos, "Identifier directly after number");
  var val = stringToNumber(this.input.slice(start, this.pos), octal);
  return this.finishToken(types$1.num, val);
};
pp.readCodePoint = function() {
  var ch = this.input.charCodeAt(this.pos), code;
  if (ch === 123) {
    if (this.options.ecmaVersion < 6)
      this.unexpected();
    var codePos = ++this.pos;
    if (code = this.readHexChar(this.input.indexOf("}", this.pos) - this.pos), ++this.pos, code > 1114111)
      this.invalidStringToken(codePos, "Code point out of bounds");
  } else
    code = this.readHexChar(4);
  return code;
};
pp.readString = function(quote) {
  var out = "", chunkStart = ++this.pos;
  for (;; ) {
    if (this.pos >= this.input.length)
      this.raise(this.start, "Unterminated string constant");
    var ch = this.input.charCodeAt(this.pos);
    if (ch === quote)
      break;
    if (ch === 92)
      out += this.input.slice(chunkStart, this.pos), out += this.readEscapedChar(!1), chunkStart = this.pos;
    else if (ch === 8232 || ch === 8233) {
      if (this.options.ecmaVersion < 10)
        this.raise(this.start, "Unterminated string constant");
      if (++this.pos, this.options.locations)
        this.curLine++, this.lineStart = this.pos;
    } else {
      if (isNewLine(ch))
        this.raise(this.start, "Unterminated string constant");
      ++this.pos;
    }
  }
  return out += this.input.slice(chunkStart, this.pos++), this.finishToken(types$1.string, out);
};
var INVALID_TEMPLATE_ESCAPE_ERROR = {};
pp.tryReadTemplateToken = function() {
  this.inTemplateElement = !0;
  try {
    this.readTmplToken();
  } catch (err) {
    if (err === INVALID_TEMPLATE_ESCAPE_ERROR)
      this.readInvalidTemplateToken();
    else
      throw err;
  }
  this.inTemplateElement = !1;
};
pp.invalidStringToken = function(position, message) {
  if (this.inTemplateElement && this.options.ecmaVersion >= 9)
    throw INVALID_TEMPLATE_ESCAPE_ERROR;
  else
    this.raise(position, message);
};
pp.readTmplToken = function() {
  var out = "", chunkStart = this.pos;
  for (;; ) {
    if (this.pos >= this.input.length)
      this.raise(this.start, "Unterminated template");
    var ch = this.input.charCodeAt(this.pos);
    if (ch === 96 || ch === 36 && this.input.charCodeAt(this.pos + 1) === 123) {
      if (this.pos === this.start && (this.type === types$1.template || this.type === types$1.invalidTemplate))
        if (ch === 36)
          return this.pos += 2, this.finishToken(types$1.dollarBraceL);
        else
          return ++this.pos, this.finishToken(types$1.backQuote);
      return out += this.input.slice(chunkStart, this.pos), this.finishToken(types$1.template, out);
    }
    if (ch === 92)
      out += this.input.slice(chunkStart, this.pos), out += this.readEscapedChar(!0), chunkStart = this.pos;
    else if (isNewLine(ch)) {
      switch (out += this.input.slice(chunkStart, this.pos), ++this.pos, ch) {
        case 13:
          if (this.input.charCodeAt(this.pos) === 10)
            ++this.pos;
        case 10:
          out += `
`;
          break;
        default:
          out += String.fromCharCode(ch);
          break;
      }
      if (this.options.locations)
        ++this.curLine, this.lineStart = this.pos;
      chunkStart = this.pos;
    } else
      ++this.pos;
  }
};
pp.readInvalidTemplateToken = function() {
  for (;this.pos < this.input.length; this.pos++)
    switch (this.input[this.pos]) {
      case "\\":
        ++this.pos;
        break;
      case "$":
        if (this.input[this.pos + 1] !== "{")
          break;
      case "`":
        return this.finishToken(types$1.invalidTemplate, this.input.slice(this.start, this.pos));
      case "\r":
        if (this.input[this.pos + 1] === `
`)
          ++this.pos;
      case `
`:
      case "\u2028":
      case "\u2029":
        ++this.curLine, this.lineStart = this.pos + 1;
        break;
    }
  this.raise(this.start, "Unterminated template");
};
pp.readEscapedChar = function(inTemplate) {
  var ch = this.input.charCodeAt(++this.pos);
  switch (++this.pos, ch) {
    case 110:
      return `
`;
    case 114:
      return "\r";
    case 120:
      return String.fromCharCode(this.readHexChar(2));
    case 117:
      return codePointToString(this.readCodePoint());
    case 116:
      return "\t";
    case 98:
      return "\b";
    case 118:
      return "\v";
    case 102:
      return "\f";
    case 13:
      if (this.input.charCodeAt(this.pos) === 10)
        ++this.pos;
    case 10:
      if (this.options.locations)
        this.lineStart = this.pos, ++this.curLine;
      return "";
    case 56:
    case 57:
      if (this.strict)
        this.invalidStringToken(this.pos - 1, "Invalid escape sequence");
      if (inTemplate) {
        var codePos = this.pos - 1;
        this.invalidStringToken(codePos, "Invalid escape sequence in template string");
      }
    default:
      if (ch >= 48 && ch <= 55) {
        var octalStr = this.input.substr(this.pos - 1, 3).match(/^[0-7]+/)[0], octal = parseInt(octalStr, 8);
        if (octal > 255)
          octalStr = octalStr.slice(0, -1), octal = parseInt(octalStr, 8);
        if (this.pos += octalStr.length - 1, ch = this.input.charCodeAt(this.pos), (octalStr !== "0" || ch === 56 || ch === 57) && (this.strict || inTemplate))
          this.invalidStringToken(this.pos - 1 - octalStr.length, inTemplate ? "Octal literal in template string" : "Octal literal in strict mode");
        return String.fromCharCode(octal);
      }
      if (isNewLine(ch)) {
        if (this.options.locations)
          this.lineStart = this.pos, ++this.curLine;
        return "";
      }
      return String.fromCharCode(ch);
  }
};
pp.readHexChar = function(len) {
  var codePos = this.pos, n = this.readInt(16, len);
  if (n === null)
    this.invalidStringToken(codePos, "Bad character escape sequence");
  return n;
};
pp.readWord1 = function() {
  this.containsEsc = !1;
  var word = "", first = !0, chunkStart = this.pos, astral = this.options.ecmaVersion >= 6;
  while (this.pos < this.input.length) {
    var ch = this.fullCharCodeAtPos();
    if (isIdentifierChar(ch, astral))
      this.pos += ch <= 65535 ? 1 : 2;
    else if (ch === 92) {
      this.containsEsc = !0, word += this.input.slice(chunkStart, this.pos);
      var escStart = this.pos;
      if (this.input.charCodeAt(++this.pos) !== 117)
        this.invalidStringToken(this.pos, "Expecting Unicode escape sequence \\uXXXX");
      ++this.pos;
      var esc = this.readCodePoint();
      if (!(first ? isIdentifierStart : isIdentifierChar)(esc, astral))
        this.invalidStringToken(escStart, "Invalid Unicode escape");
      word += codePointToString(esc), chunkStart = this.pos;
    } else
      break;
    first = !1;
  }
  return word + this.input.slice(chunkStart, this.pos);
};
pp.readWord = function() {
  var word = this.readWord1(), type = types$1.name;
  if (this.keywords.test(word)) {
    var kw = getKeyword(word);
    if (!this.containsEsc || kw !== types$1._in && kw !== types$1._instanceof)
      type = kw;
  }
  return this.finishToken(type, word);
};
var version = "8.19.2";
Parser.acorn = {
  Parser,
  version,
  defaultOptions,
  Position,
  SourceLocation,
  getLineInfo,
  Node,
  TokenType,
  tokTypes: types$1,
  keywordTypes: keywords,
  TokContext,
  tokContexts: types,
  isIdentifierChar,
  isIdentifierStart,
  Token,
  isNewLine,
  lineBreak,
  lineBreakG,
  nonASCIIwhitespace
};
function parse(input, options) {
  return Parser.parse(input, options);
}
function parseExpressionAt(input, pos, options) {
  return Parser.parseExpressionAt(input, pos, options);
}
function tokenizer(input, options) {
  return Parser.tokenizer(input, options);
}

// ../../node_modules/@sveltejs/acorn-typescript/index.js
var startsExpr2 = !0, acornTypeScriptMap = /* @__PURE__ */ new WeakMap;
function generateAcornTypeScript(_acorn) {
  let acorn = _acorn.Parser.acorn || _acorn, acornTypeScript = acornTypeScriptMap.get(acorn);
  if (!acornTypeScript) {
    let tokenIsLiteralPropertyName = function(token) {
      return token === tokTypes.name || token === tokTypes.string || token === tokTypes.num || keywordTypeValues.includes(token) || tsKwTokenTypeValues.includes(token);
    }, tokenIsKeywordOrIdentifier = function(token) {
      return token === tokTypes.name || keywordTypeValues.includes(token) || tsKwTokenTypeValues.includes(token);
    }, tokenIsIdentifier = function(token) {
      return token === tokTypes.name || tsKwTokenTypeValues.includes(token);
    }, tokenIsTSDeclarationStart = function(token) {
      return token === tsKwTokenType.abstract || token === tsKwTokenType.declare || token === tsKwTokenType.enum || token === tsKwTokenType.module || token === tsKwTokenType.namespace || token === tsKwTokenType.interface || token === tsKwTokenType.type;
    }, tokenIsTSTypeOperator = function(token) {
      return token === tsKwTokenType.keyof || token === tsKwTokenType.readonly || token === tsKwTokenType.unique;
    }, tokenIsTemplate = function(token) {
      return token === tokTypes.invalidTemplate;
    }, { tokTypes, keywordTypes } = acorn, keywordTypeValues = Object.values(keywordTypes), tsKwTokenType = generateTsKwTokenType(), tsKwTokenTypeValues = Object.values(tsKwTokenType), tsTokenType = generateTsTokenType(), tsTokenContext = generateTsTokenContext(), tsKeywordsRegExp = new RegExp(`^(?:${Object.keys(tsKwTokenType).join("|")})$`);
    tsTokenType.jsxTagStart.updateContext = function() {
      this.context.push(tsTokenContext.tc_expr), this.context.push(tsTokenContext.tc_oTag), this.exprAllowed = !1;
    }, tsTokenType.jsxTagEnd.updateContext = function(prevType) {
      let out = this.context.pop();
      if (out === tsTokenContext.tc_oTag && prevType === tokTypes.slash || out === tsTokenContext.tc_cTag)
        this.context.pop(), this.exprAllowed = this.curContext() === tsTokenContext.tc_expr;
      else
        this.exprAllowed = !0;
    }, acornTypeScript = {
      tokTypes: {
        ...tsKwTokenType,
        ...tsTokenType
      },
      tokContexts: {
        ...tsTokenContext
      },
      keywordsRegExp: tsKeywordsRegExp,
      tokenIsLiteralPropertyName,
      tokenIsKeywordOrIdentifier,
      tokenIsIdentifier,
      tokenIsTSDeclarationStart,
      tokenIsTSTypeOperator,
      tokenIsTemplate
    };
  }
  return acornTypeScript;
  function kwLike(_name, options = {}) {
    return new acorn.TokenType("name", options);
  }
  function generateTsTokenContext() {
    return {
      tc_oTag: new acorn.TokContext("<tag", !1, !1),
      tc_cTag: new acorn.TokContext("</tag", !1, !1),
      tc_expr: new acorn.TokContext("<tag>...</tag>", !0, !0)
    };
  }
  function generateTsTokenType() {
    return {
      at: new acorn.TokenType("@"),
      jsxName: new acorn.TokenType("jsxName"),
      jsxText: new acorn.TokenType("jsxText", { beforeExpr: !0 }),
      jsxTagStart: new acorn.TokenType("jsxTagStart", { startsExpr: !0 }),
      jsxTagEnd: new acorn.TokenType("jsxTagEnd")
    };
  }
  function generateTsKwTokenType() {
    return {
      assert: kwLike("assert", { startsExpr: startsExpr2 }),
      asserts: kwLike("asserts", { startsExpr: startsExpr2 }),
      global: kwLike("global", { startsExpr: startsExpr2 }),
      keyof: kwLike("keyof", { startsExpr: startsExpr2 }),
      readonly: kwLike("readonly", { startsExpr: startsExpr2 }),
      unique: kwLike("unique", { startsExpr: startsExpr2 }),
      abstract: kwLike("abstract", { startsExpr: startsExpr2 }),
      declare: kwLike("declare", { startsExpr: startsExpr2 }),
      enum: kwLike("enum", { startsExpr: startsExpr2 }),
      module: kwLike("module", { startsExpr: startsExpr2 }),
      namespace: kwLike("namespace", { startsExpr: startsExpr2 }),
      interface: kwLike("interface", { startsExpr: startsExpr2 }),
      type: kwLike("type", { startsExpr: startsExpr2 })
    };
  }
}
var TS_SCOPE_OTHER = 1048576, TS_SCOPE_TS_MODULE = 2097152, BIND_KIND_VALUE = 1, BIND_KIND_TYPE = 2, BIND_SCOPE_VAR = 4, BIND_SCOPE_LEXICAL = 8, BIND_SCOPE_FUNCTION = 16, BIND_FLAGS_NONE = 64, BIND_FLAGS_CLASS = 128, BIND_FLAGS_TS_ENUM = 256, BIND_FLAGS_TS_CONST_ENUM = 512, BIND_FLAGS_TS_EXPORT_ONLY = 1024, BIND_CLASS = BIND_KIND_VALUE | BIND_KIND_TYPE | BIND_SCOPE_LEXICAL | BIND_FLAGS_CLASS, BIND_LEXICAL2 = BIND_KIND_VALUE | 0 | BIND_SCOPE_LEXICAL | 0, BIND_VAR2 = BIND_KIND_VALUE | 0 | BIND_SCOPE_VAR | 0, BIND_FUNCTION2 = BIND_KIND_VALUE | 0 | BIND_SCOPE_FUNCTION | 0, BIND_TS_INTERFACE = 0 | BIND_KIND_TYPE | 0 | BIND_FLAGS_CLASS, BIND_TS_TYPE = 0 | BIND_KIND_TYPE | 0 | 0, BIND_TS_ENUM = BIND_KIND_VALUE | BIND_KIND_TYPE | BIND_SCOPE_LEXICAL | BIND_FLAGS_TS_ENUM, BIND_TS_AMBIENT = 0 | BIND_FLAGS_TS_EXPORT_ONLY, BIND_NONE2 = 0 | BIND_FLAGS_NONE, BIND_OUTSIDE2 = BIND_KIND_VALUE | 0 | 0 | BIND_FLAGS_NONE, BIND_TS_CONST_ENUM = BIND_TS_ENUM | BIND_FLAGS_TS_CONST_ENUM, BIND_TS_NAMESPACE = 0 | BIND_FLAGS_TS_EXPORT_ONLY, CLASS_ELEMENT_FLAG_STATIC = 4, CLASS_ELEMENT_KIND_GETTER = 2, CLASS_ELEMENT_KIND_SETTER = 1, CLASS_ELEMENT_KIND_ACCESSOR = CLASS_ELEMENT_KIND_GETTER | CLASS_ELEMENT_KIND_SETTER, CLASS_ELEMENT_STATIC_GETTER = CLASS_ELEMENT_KIND_GETTER | CLASS_ELEMENT_FLAG_STATIC, CLASS_ELEMENT_STATIC_SETTER = CLASS_ELEMENT_KIND_SETTER | CLASS_ELEMENT_FLAG_STATIC, skipWhiteSpaceInLine = /(?:[^\S\n\r\u2028\u2029]|\/\/.*|\/\*.*?\*\/)*/y, skipWhiteSpaceToLineBreak = new RegExp("(?=(" + skipWhiteSpaceInLine.source + "))\\1" + /(?=[\n\r\u2028\u2029]|\/\*(?!.*?\*\/)|$)/.source, "y"), DestructuringErrors2 = class {
  constructor() {
    this.shorthandAssign = this.trailingComma = this.parenthesizedAssign = this.parenthesizedBind = this.doubleProto = -1;
  }
};
function resolvePrivateNameConflict(current, element) {
  let next = "true";
  if (element.type === "MethodDefinition" && (element.kind === "get" || element.kind === "set"))
    next = (element.static ? "s" : "i") + element.kind;
  if (current === "iget" && next === "iset" || current === "iset" && next === "iget" || current === "sget" && next === "sset" || current === "sset" && next === "sget")
    return [!1, "true"];
  if (!current)
    return [!1, next];
  return [!0, current];
}
function checkKeyName2(node, name) {
  let { computed, key } = node;
  return !computed && (key.type === "Identifier" && key.name === name || key.type === "Literal" && key.value === name);
}
var TypeScriptError = {
  AbstractMethodHasImplementation: ({ methodName }) => `Method '${methodName}' cannot have an implementation because it is marked abstract.`,
  AbstractPropertyHasInitializer: ({ propertyName }) => `Property '${propertyName}' cannot have an initializer because it is marked abstract.`,
  AccesorCannotDeclareThisParameter: "'get' and 'set' accessors cannot declare 'this' parameters.",
  AccesorCannotHaveTypeParameters: "An accessor cannot have type parameters.",
  CannotFindName: ({ name }) => `Cannot find name '${name}'.`,
  ClassMethodHasDeclare: "Class methods cannot have the 'declare' modifier.",
  ClassMethodHasReadonly: "Class methods cannot have the 'readonly' modifier.",
  ConstInitiailizerMustBeStringOrNumericLiteralOrLiteralEnumReference: "A 'const' initializer in an ambient context must be a string or numeric literal or literal enum reference.",
  ConstructorHasTypeParameters: "Type parameters cannot appear on a constructor declaration.",
  DeclareAccessor: ({ kind }) => `'declare' is not allowed in ${kind}ters.`,
  DeclareClassFieldHasInitializer: "Initializers are not allowed in ambient contexts.",
  DeclareFunctionHasImplementation: "An implementation cannot be declared in ambient contexts.",
  DuplicateAccessibilityModifier: () => "Accessibility modifier already seen.",
  DuplicateModifier: ({ modifier }) => `Duplicate modifier: '${modifier}'.`,
  EmptyHeritageClauseType: ({ token }) => `'${token}' list cannot be empty.`,
  EmptyTypeArguments: "Type argument list cannot be empty.",
  EmptyTypeParameters: "Type parameter list cannot be empty.",
  ExpectedAmbientAfterExportDeclare: "'export declare' must be followed by an ambient declaration.",
  ImportAliasHasImportType: "An import alias can not use 'import type'.",
  IncompatibleModifiers: ({ modifiers }) => `'${modifiers[0]}' modifier cannot be used with '${modifiers[1]}' modifier.`,
  IndexSignatureHasAbstract: "Index signatures cannot have the 'abstract' modifier.",
  IndexSignatureHasAccessibility: ({ modifier }) => `Index signatures cannot have an accessibility modifier ('${modifier}').`,
  IndexSignatureHasDeclare: "Index signatures cannot have the 'declare' modifier.",
  IndexSignatureHasOverride: "'override' modifier cannot appear on an index signature.",
  IndexSignatureHasStatic: "Index signatures cannot have the 'static' modifier.",
  InitializerNotAllowedInAmbientContext: "Initializers are not allowed in ambient contexts.",
  InvalidModifierOnTypeMember: ({ modifier }) => `'${modifier}' modifier cannot appear on a type member.`,
  InvalidModifierOnTypeParameter: ({ modifier }) => `'${modifier}' modifier cannot appear on a type parameter.`,
  InvalidModifierOnTypeParameterPositions: ({ modifier }) => `'${modifier}' modifier can only appear on a type parameter of a class, interface or type alias.`,
  InvalidModifiersOrder: ({ orderedModifiers }) => `'${orderedModifiers[0]}' modifier must precede '${orderedModifiers[1]}' modifier.`,
  InvalidPropertyAccessAfterInstantiationExpression: "Invalid property access after an instantiation expression. You can either wrap the instantiation expression in parentheses, or delete the type arguments.",
  InvalidTupleMemberLabel: "Tuple members must be labeled with a simple identifier.",
  MissingInterfaceName: "'interface' declarations must be followed by an identifier.",
  NonAbstractClassHasAbstractMethod: "Abstract methods can only appear within an abstract class.",
  NonClassMethodPropertyHasAbstractModifer: "'abstract' modifier can only appear on a class, method, or property declaration.",
  OptionalTypeBeforeRequired: "A required element cannot follow an optional element.",
  OverrideNotInSubClass: "This member cannot have an 'override' modifier because its containing class does not extend another class.",
  PatternIsOptional: "A binding pattern parameter cannot be optional in an implementation signature.",
  PrivateElementHasAbstract: "Private elements cannot have the 'abstract' modifier.",
  PrivateElementHasAccessibility: ({ modifier }) => `Private elements cannot have an accessibility modifier ('${modifier}').`,
  PrivateMethodsHasAccessibility: ({ modifier }) => `Private methods cannot have an accessibility modifier ('${modifier}').`,
  ReadonlyForMethodSignature: "'readonly' modifier can only appear on a property declaration or index signature.",
  ReservedArrowTypeParam: "This syntax is reserved in files with the .mts or .cts extension. Add a trailing comma, as in `<T,>() => ...`.",
  ReservedTypeAssertion: "This syntax is reserved in files with the .mts or .cts extension. Use an `as` expression instead.",
  SetAccesorCannotHaveOptionalParameter: "A 'set' accessor cannot have an optional parameter.",
  SetAccesorCannotHaveRestParameter: "A 'set' accessor cannot have rest parameter.",
  SetAccesorCannotHaveReturnType: "A 'set' accessor cannot have a return type annotation.",
  SingleTypeParameterWithoutTrailingComma: ({ typeParameterName }) => `Single type parameter ${typeParameterName} should have a trailing comma. Example usage: <${typeParameterName},>.`,
  StaticBlockCannotHaveModifier: "Static class blocks cannot have any modifier.",
  TypeAnnotationAfterAssign: "Type annotations must come before default assignments, e.g. instead of `age = 25: number` use `age: number = 25`.",
  TypeImportCannotSpecifyDefaultAndNamed: "A type-only import can specify a default import or named bindings, but not both.",
  TypeModifierIsUsedInTypeExports: "The 'type' modifier cannot be used on a named export when 'export type' is used on its export statement.",
  TypeModifierIsUsedInTypeImports: "The 'type' modifier cannot be used on a named import when 'import type' is used on its import statement.",
  UnexpectedParameterModifier: "A parameter property is only allowed in a constructor implementation.",
  UnexpectedReadonly: "'readonly' type modifier is only permitted on array and tuple literal types.",
  GenericsEndWithComma: "Trailing comma is not allowed at the end of generics.",
  UnexpectedTypeAnnotation: "Did not expect a type annotation here.",
  UnexpectedTypeCastInParameter: "Unexpected type cast in parameter position.",
  UnsupportedImportTypeArgument: "Argument in a type import must be a string literal.",
  UnsupportedParameterPropertyKind: "A parameter property may not be declared using a binding pattern.",
  UnsupportedSignatureParameterKind: ({ type }) => `Name in a signature must be an Identifier, ObjectPattern or ArrayPattern, instead got ${type}.`,
  LetInLexicalBinding: "'let' is not allowed to be used as a name in 'let' or 'const' declarations."
}, DecoratorsError = {
  UnexpectedLeadingDecorator: "Leading decorators must be attached to a class declaration.",
  DecoratorConstructor: "Decorators can't be used with a constructor. Did you mean '@dec class { ... }'?",
  TrailingDecorator: "Decorators must be attached to a class element.",
  SpreadElementDecorator: "Decorators can't be used with SpreadElement"
};
function generateParseDecorators(Parse, acornTypeScript, acorn) {
  let { tokTypes: tt } = acorn, { tokTypes } = acornTypeScript;
  return class extends Parse {
    takeDecorators(node) {
      let decorators = this.decoratorStack[this.decoratorStack.length - 1];
      if (decorators.length)
        node.decorators = decorators, this.resetStartLocationFromNode(node, decorators[0]), this.decoratorStack[this.decoratorStack.length - 1] = [];
    }
    parseDecorators(allowExport) {
      let currentContextDecorators = this.decoratorStack[this.decoratorStack.length - 1];
      while (this.match(tokTypes.at)) {
        let decorator = this.parseDecorator();
        currentContextDecorators.push(decorator);
      }
      if (this.match(tt._export)) {
        if (!allowExport)
          this.unexpected();
      } else if (!this.canHaveLeadingDecorator())
        this.raise(this.start, DecoratorsError.UnexpectedLeadingDecorator);
    }
    parseDecorator() {
      let node = this.startNode();
      this.next(), this.decoratorStack.push([]);
      let startPos = this.start, startLoc = this.startLoc, expr;
      if (this.match(tt.parenL)) {
        let startPos2 = this.start, startLoc2 = this.startLoc;
        if (this.next(), expr = this.parseExpression(), this.expect(tt.parenR), this.options.preserveParens) {
          let par = this.startNodeAt(startPos2, startLoc2);
          par.expression = expr, expr = this.finishNode(par, "ParenthesizedExpression");
        }
      } else {
        expr = this.parseIdent(!1);
        while (this.eat(tt.dot)) {
          let node2 = this.startNodeAt(startPos, startLoc);
          node2.object = expr, node2.property = this.parseIdent(!0), node2.computed = !1, expr = this.finishNode(node2, "MemberExpression");
        }
      }
      return node.expression = this.parseMaybeDecoratorArguments(expr), this.decoratorStack.pop(), this.finishNode(node, "Decorator");
    }
    parseMaybeDecoratorArguments(expr) {
      if (this.eat(tt.parenL)) {
        let node = this.startNodeAtNode(expr);
        return node.callee = expr, node.arguments = this.parseExprList(tt.parenR, !1), this.finishNode(node, "CallExpression");
      }
      return expr;
    }
  };
}
var xhtml_default = {
  quot: '"',
  amp: "&",
  apos: "'",
  lt: "<",
  gt: ">",
  nbsp: "\xA0",
  iexcl: "\xA1",
  cent: "\xA2",
  pound: "\xA3",
  curren: "\xA4",
  yen: "\xA5",
  brvbar: "\xA6",
  sect: "\xA7",
  uml: "\xA8",
  copy: "\xA9",
  ordf: "\xAA",
  laquo: "\xAB",
  not: "\xAC",
  shy: "\xAD",
  reg: "\xAE",
  macr: "\xAF",
  deg: "\xB0",
  plusmn: "\xB1",
  sup2: "\xB2",
  sup3: "\xB3",
  acute: "\xB4",
  micro: "\xB5",
  para: "\xB6",
  middot: "\xB7",
  cedil: "\xB8",
  sup1: "\xB9",
  ordm: "\xBA",
  raquo: "\xBB",
  frac14: "\xBC",
  frac12: "\xBD",
  frac34: "\xBE",
  iquest: "\xBF",
  Agrave: "\xC0",
  Aacute: "\xC1",
  Acirc: "\xC2",
  Atilde: "\xC3",
  Auml: "\xC4",
  Aring: "\xC5",
  AElig: "\xC6",
  Ccedil: "\xC7",
  Egrave: "\xC8",
  Eacute: "\xC9",
  Ecirc: "\xCA",
  Euml: "\xCB",
  Igrave: "\xCC",
  Iacute: "\xCD",
  Icirc: "\xCE",
  Iuml: "\xCF",
  ETH: "\xD0",
  Ntilde: "\xD1",
  Ograve: "\xD2",
  Oacute: "\xD3",
  Ocirc: "\xD4",
  Otilde: "\xD5",
  Ouml: "\xD6",
  times: "\xD7",
  Oslash: "\xD8",
  Ugrave: "\xD9",
  Uacute: "\xDA",
  Ucirc: "\xDB",
  Uuml: "\xDC",
  Yacute: "\xDD",
  THORN: "\xDE",
  szlig: "\xDF",
  agrave: "\xE0",
  aacute: "\xE1",
  acirc: "\xE2",
  atilde: "\xE3",
  auml: "\xE4",
  aring: "\xE5",
  aelig: "\xE6",
  ccedil: "\xE7",
  egrave: "\xE8",
  eacute: "\xE9",
  ecirc: "\xEA",
  euml: "\xEB",
  igrave: "\xEC",
  iacute: "\xED",
  icirc: "\xEE",
  iuml: "\xEF",
  eth: "\xF0",
  ntilde: "\xF1",
  ograve: "\xF2",
  oacute: "\xF3",
  ocirc: "\xF4",
  otilde: "\xF5",
  ouml: "\xF6",
  divide: "\xF7",
  oslash: "\xF8",
  ugrave: "\xF9",
  uacute: "\xFA",
  ucirc: "\xFB",
  uuml: "\xFC",
  yacute: "\xFD",
  thorn: "\xFE",
  yuml: "\xFF",
  OElig: "\u0152",
  oelig: "\u0153",
  Scaron: "\u0160",
  scaron: "\u0161",
  Yuml: "\u0178",
  fnof: "\u0192",
  circ: "\u02C6",
  tilde: "\u02DC",
  Alpha: "\u0391",
  Beta: "\u0392",
  Gamma: "\u0393",
  Delta: "\u0394",
  Epsilon: "\u0395",
  Zeta: "\u0396",
  Eta: "\u0397",
  Theta: "\u0398",
  Iota: "\u0399",
  Kappa: "\u039A",
  Lambda: "\u039B",
  Mu: "\u039C",
  Nu: "\u039D",
  Xi: "\u039E",
  Omicron: "\u039F",
  Pi: "\u03A0",
  Rho: "\u03A1",
  Sigma: "\u03A3",
  Tau: "\u03A4",
  Upsilon: "\u03A5",
  Phi: "\u03A6",
  Chi: "\u03A7",
  Psi: "\u03A8",
  Omega: "\u03A9",
  alpha: "\u03B1",
  beta: "\u03B2",
  gamma: "\u03B3",
  delta: "\u03B4",
  epsilon: "\u03B5",
  zeta: "\u03B6",
  eta: "\u03B7",
  theta: "\u03B8",
  iota: "\u03B9",
  kappa: "\u03BA",
  lambda: "\u03BB",
  mu: "\u03BC",
  nu: "\u03BD",
  xi: "\u03BE",
  omicron: "\u03BF",
  pi: "\u03C0",
  rho: "\u03C1",
  sigmaf: "\u03C2",
  sigma: "\u03C3",
  tau: "\u03C4",
  upsilon: "\u03C5",
  phi: "\u03C6",
  chi: "\u03C7",
  psi: "\u03C8",
  omega: "\u03C9",
  thetasym: "\u03D1",
  upsih: "\u03D2",
  piv: "\u03D6",
  ensp: "\u2002",
  emsp: "\u2003",
  thinsp: "\u2009",
  zwnj: "\u200C",
  zwj: "\u200D",
  lrm: "\u200E",
  rlm: "\u200F",
  ndash: "\u2013",
  mdash: "\u2014",
  lsquo: "\u2018",
  rsquo: "\u2019",
  sbquo: "\u201A",
  ldquo: "\u201C",
  rdquo: "\u201D",
  bdquo: "\u201E",
  dagger: "\u2020",
  Dagger: "\u2021",
  bull: "\u2022",
  hellip: "\u2026",
  permil: "\u2030",
  prime: "\u2032",
  Prime: "\u2033",
  lsaquo: "\u2039",
  rsaquo: "\u203A",
  oline: "\u203E",
  frasl: "\u2044",
  euro: "\u20AC",
  image: "\u2111",
  weierp: "\u2118",
  real: "\u211C",
  trade: "\u2122",
  alefsym: "\u2135",
  larr: "\u2190",
  uarr: "\u2191",
  rarr: "\u2192",
  darr: "\u2193",
  harr: "\u2194",
  crarr: "\u21B5",
  lArr: "\u21D0",
  uArr: "\u21D1",
  rArr: "\u21D2",
  dArr: "\u21D3",
  hArr: "\u21D4",
  forall: "\u2200",
  part: "\u2202",
  exist: "\u2203",
  empty: "\u2205",
  nabla: "\u2207",
  isin: "\u2208",
  notin: "\u2209",
  ni: "\u220B",
  prod: "\u220F",
  sum: "\u2211",
  minus: "\u2212",
  lowast: "\u2217",
  radic: "\u221A",
  prop: "\u221D",
  infin: "\u221E",
  ang: "\u2220",
  and: "\u2227",
  or: "\u2228",
  cap: "\u2229",
  cup: "\u222A",
  int: "\u222B",
  there4: "\u2234",
  sim: "\u223C",
  cong: "\u2245",
  asymp: "\u2248",
  ne: "\u2260",
  equiv: "\u2261",
  le: "\u2264",
  ge: "\u2265",
  sub: "\u2282",
  sup: "\u2283",
  nsub: "\u2284",
  sube: "\u2286",
  supe: "\u2287",
  oplus: "\u2295",
  otimes: "\u2297",
  perp: "\u22A5",
  sdot: "\u22C5",
  lceil: "\u2308",
  rceil: "\u2309",
  lfloor: "\u230A",
  rfloor: "\u230B",
  lang: "\u2329",
  rang: "\u232A",
  loz: "\u25CA",
  spades: "\u2660",
  clubs: "\u2663",
  hearts: "\u2665",
  diams: "\u2666"
}, hexNumber = /^[\da-fA-F]+$/, decimalNumber = /^\d+$/;
function getQualifiedJSXName(object) {
  if (!object)
    return object;
  if (object.type === "JSXIdentifier")
    return object.name;
  if (object.type === "JSXNamespacedName")
    return object.namespace.name + ":" + object.name.name;
  if (object.type === "JSXMemberExpression")
    return getQualifiedJSXName(object.object) + "." + getQualifiedJSXName(object.property);
}
function generateJsxParser(acorn, acornTypeScript, Parser, jsxOptions) {
  let tt = acorn.tokTypes, tok = acornTypeScript.tokTypes, { isNewLine, isIdentifierChar } = acorn, options = Object.assign({
    allowNamespaces: !0,
    allowNamespacedObjects: !0
  }, jsxOptions || {});
  return class extends Parser {
    jsx_readToken() {
      let out = "", chunkStart = this.pos;
      for (;; ) {
        if (this.pos >= this.input.length)
          this.raise(this.start, "Unterminated JSX contents");
        let ch = this.input.charCodeAt(this.pos);
        switch (ch) {
          case 60:
          case 123:
            if (this.pos === this.start) {
              if (ch === 60 && this.exprAllowed)
                return ++this.pos, this.finishToken(tok.jsxTagStart);
              return this.getTokenFromCode(ch);
            }
            return out += this.input.slice(chunkStart, this.pos), this.finishToken(tok.jsxText, out);
          case 38:
            out += this.input.slice(chunkStart, this.pos), out += this.jsx_readEntity(), chunkStart = this.pos;
            break;
          case 62:
          case 125:
            this.raise(this.pos, "Unexpected token `" + this.input[this.pos] + "`. Did you mean `" + (ch === 62 ? "&gt;" : "&rbrace;") + '` or `{"' + this.input[this.pos] + '"}`?');
          default:
            if (isNewLine(ch))
              out += this.input.slice(chunkStart, this.pos), out += this.jsx_readNewLine(!0), chunkStart = this.pos;
            else
              ++this.pos;
        }
      }
    }
    jsx_readNewLine(normalizeCRLF) {
      let ch = this.input.charCodeAt(this.pos), out;
      if (++this.pos, ch === 13 && this.input.charCodeAt(this.pos) === 10)
        ++this.pos, out = normalizeCRLF ? `
` : `\r
`;
      else
        out = String.fromCharCode(ch);
      if (this.options.locations)
        ++this.curLine, this.lineStart = this.pos;
      return out;
    }
    jsx_readString(quote) {
      let out = "", chunkStart = ++this.pos;
      for (;; ) {
        if (this.pos >= this.input.length)
          this.raise(this.start, "Unterminated string constant");
        let ch = this.input.charCodeAt(this.pos);
        if (ch === quote)
          break;
        if (ch === 38)
          out += this.input.slice(chunkStart, this.pos), out += this.jsx_readEntity(), chunkStart = this.pos;
        else if (isNewLine(ch))
          out += this.input.slice(chunkStart, this.pos), out += this.jsx_readNewLine(!1), chunkStart = this.pos;
        else
          ++this.pos;
      }
      return out += this.input.slice(chunkStart, this.pos++), this.finishToken(tt.string, out);
    }
    jsx_readEntity() {
      let str = "", count = 0, entity, ch = this.input[this.pos];
      if (ch !== "&")
        this.raise(this.pos, "Entity must start with an ampersand");
      let startPos = ++this.pos;
      while (this.pos < this.input.length && count++ < 10) {
        if (ch = this.input[this.pos++], ch === ";") {
          if (str[0] === "#") {
            let value;
            if (str[1] === "x" || str[1] === "X") {
              if (str = str.substr(2), hexNumber.test(str))
                value = parseInt(str, 16);
            } else if (str = str.substr(1), decimalNumber.test(str))
              value = parseInt(str, 10);
            if (value !== void 0 && value <= 1114111)
              entity = String.fromCodePoint(value);
          } else if (Object.prototype.hasOwnProperty.call(xhtml_default, str))
            entity = xhtml_default[str];
          break;
        }
        str += ch;
      }
      if (entity === void 0)
        return this.pos = startPos, "&";
      return entity;
    }
    jsx_readWord() {
      let ch, start = this.pos;
      do
        ch = this.input.charCodeAt(++this.pos);
      while (isIdentifierChar(ch) || ch === 45);
      return this.finishToken(tok.jsxName, this.input.slice(start, this.pos));
    }
    jsx_parseIdentifier() {
      let node = this.startNode();
      if (this.type === tok.jsxName)
        node.name = this.value;
      else if (this.type.keyword)
        node.name = this.type.keyword;
      else
        this.unexpected();
      return this.next(), this.finishNode(node, "JSXIdentifier");
    }
    jsx_parseNamespacedName() {
      let startPos = this.start, startLoc = this.startLoc, name = this.jsx_parseIdentifier();
      if (!options.allowNamespaces || !this.eat(tt.colon))
        return name;
      var node = this.startNodeAt(startPos, startLoc);
      return node.namespace = name, node.name = this.jsx_parseIdentifier(), this.finishNode(node, "JSXNamespacedName");
    }
    jsx_parseElementName() {
      if (this.type === tok.jsxTagEnd)
        return "";
      let startPos = this.start, startLoc = this.startLoc, node = this.jsx_parseNamespacedName();
      if (this.type === tt.dot && node.type === "JSXNamespacedName" && !options.allowNamespacedObjects)
        this.unexpected();
      while (this.eat(tt.dot)) {
        let newNode = this.startNodeAt(startPos, startLoc);
        newNode.object = node, newNode.property = this.jsx_parseIdentifier(), node = this.finishNode(newNode, "JSXMemberExpression");
      }
      return node;
    }
    jsx_parseAttributeValue() {
      switch (this.type) {
        case tt.braceL:
          let node = this.jsx_parseExpressionContainer();
          if (node.expression.type === "JSXEmptyExpression")
            this.raise(node.start, "JSX attributes must only be assigned a non-empty expression");
          return node;
        case tok.jsxTagStart:
        case tt.string:
          return this.parseExprAtom();
        default:
          this.raise(this.start, "JSX value should be either an expression or a quoted JSX text");
      }
    }
    jsx_parseEmptyExpression() {
      let node = this.startNodeAt(this.lastTokEnd, this.lastTokEndLoc);
      return this.finishNodeAt(node, "JSXEmptyExpression", this.start, this.startLoc);
    }
    jsx_parseExpressionContainer() {
      let node = this.startNode();
      if (this.next(), this.eat(tt.ellipsis))
        return node.expression = this.parseExpression(), this.expect(tt.braceR), this.finishNode(node, "JSXSpreadChild");
      return node.expression = this.type === tt.braceR ? this.jsx_parseEmptyExpression() : this.parseExpression(), this.expect(tt.braceR), this.finishNode(node, "JSXExpressionContainer");
    }
    jsx_parseAttribute() {
      let node = this.startNode();
      if (this.eat(tt.braceL))
        return this.expect(tt.ellipsis), node.argument = this.parseMaybeAssign(), this.expect(tt.braceR), this.finishNode(node, "JSXSpreadAttribute");
      return node.name = this.jsx_parseNamespacedName(), node.value = this.eat(tt.eq) ? this.jsx_parseAttributeValue() : null, this.finishNode(node, "JSXAttribute");
    }
    jsx_parseOpeningElementAt(startPos, startLoc) {
      let node = this.startNodeAt(startPos, startLoc);
      node.attributes = [];
      let nodeName = this.jsx_parseElementName();
      if (nodeName)
        node.name = nodeName;
      while (this.type !== tt.slash && this.type !== tok.jsxTagEnd)
        node.attributes.push(this.jsx_parseAttribute());
      return node.selfClosing = this.eat(tt.slash), this.expect(tok.jsxTagEnd), this.finishNode(node, nodeName ? "JSXOpeningElement" : "JSXOpeningFragment");
    }
    jsx_parseClosingElementAt(startPos, startLoc) {
      let node = this.startNodeAt(startPos, startLoc), nodeName = this.jsx_parseElementName();
      if (nodeName)
        node.name = nodeName;
      return this.expect(tok.jsxTagEnd), this.finishNode(node, nodeName ? "JSXClosingElement" : "JSXClosingFragment");
    }
    jsx_parseElementAt(startPos, startLoc) {
      let node = this.startNodeAt(startPos, startLoc), children = [], openingElement = this.jsx_parseOpeningElementAt(startPos, startLoc), closingElement = null;
      if (!openingElement.selfClosing) {
        contents:
          for (;; )
            switch (this.type) {
              case tok.jsxTagStart:
                if (startPos = this.start, startLoc = this.startLoc, this.next(), this.eat(tt.slash)) {
                  closingElement = this.jsx_parseClosingElementAt(startPos, startLoc);
                  break contents;
                }
                children.push(this.jsx_parseElementAt(startPos, startLoc));
                break;
              case tok.jsxText:
                children.push(this.parseExprAtom());
                break;
              case tt.braceL:
                children.push(this.jsx_parseExpressionContainer());
                break;
              default:
                this.unexpected();
            }
        if (getQualifiedJSXName(closingElement.name) !== getQualifiedJSXName(openingElement.name))
          this.raise(closingElement.start, "Expected corresponding JSX closing tag for <" + getQualifiedJSXName(openingElement.name) + ">");
      }
      let fragmentOrElement = openingElement.name ? "Element" : "Fragment";
      if (node["opening" + fragmentOrElement] = openingElement, node["closing" + fragmentOrElement] = closingElement, node.children = children, this.type === tt.relational && this.value === "<")
        this.raise(this.start, "Adjacent JSX elements must be wrapped in an enclosing tag");
      return this.finishNode(node, "JSX" + fragmentOrElement);
    }
    jsx_parseText() {
      let node = this.parseLiteral(this.value);
      return node.type = "JSXText", node;
    }
    jsx_parseElement() {
      let startPos = this.start, startLoc = this.startLoc;
      return this.next(), this.jsx_parseElementAt(startPos, startLoc);
    }
  };
}
function generateParseImportAssertions(Parse, acornTypeScript, acorn) {
  let { tokTypes } = acornTypeScript, { tokTypes: tt } = acorn;
  return class extends Parse {
    parseMaybeImportAttributes(node) {
      if (this.type === tt._with || this.type === tokTypes.assert) {
        this.next();
        let attributes = this.parseImportAttributes();
        if (attributes)
          node.attributes = attributes;
      }
    }
    parseImportAttributes() {
      this.expect(tt.braceL);
      let attrs = this.parseWithEntries();
      return this.expect(tt.braceR), attrs;
    }
    parseWithEntries() {
      let attrs = [], attrNames = /* @__PURE__ */ new Set;
      do {
        if (this.type === tt.braceR)
          break;
        let node = this.startNode(), withionKeyNode;
        if (this.type === tt.string)
          withionKeyNode = this.parseLiteral(this.value);
        else
          withionKeyNode = this.parseIdent(!0);
        if (this.next(), node.key = withionKeyNode, attrNames.has(node.key.name))
          this.raise(this.pos, "Duplicated key in attributes");
        if (attrNames.add(node.key.name), this.type !== tt.string)
          this.raise(this.pos, "Only string is supported as an attribute value");
        node.value = this.parseLiteral(this.value), attrs.push(this.finishNode(node, "ImportAttribute"));
      } while (this.eat(tt.comma));
      return attrs;
    }
  };
}
var parserCallbackNames = [
  "onToken",
  "onComment",
  "onInsertedSemicolon",
  "onTrailingComma"
];
function makeOutputBuffer() {
  return {
    _tag: "BufferedParserEvents",
    segments: []
  };
}
var emptyOutputBuffer = makeOutputBuffer();
function hasEvents(output) {
  return output.segments.length > 0;
}
var ParseEffects = class {
  constructor(options, state) {
    this.options = options, this.state = state, this.callbacks = {}, this.callbackWrappers = {}, this.frames = [], this.undoLog = [], this.hasCallbacks = this.captureCallbacks();
  }
  get active() {
    return this.frames.length > 0;
  }
  begin() {
    let frame = {
      _tag: "ParseEffectFrame",
      depth: this.frames.length,
      undoMark: this.undoLog.length,
      checkpoint: this.state?.capture()
    };
    if (this.frames.push(frame), frame.depth === 0 && this.hasCallbacks)
      this.activateCallbacks();
    return frame;
  }
  commit(frame) {
    this.close(frame);
    let parent = this.currentFrame();
    if (parent) {
      if (frame.output)
        this.appendOutput(this.outputFor(parent), frame.output);
      return;
    }
    if (this.undoLog.length = frame.undoMark, frame.output)
      this.flush(frame.output);
  }
  rollback(frame) {
    this.close(frame), this.unwind(frame.undoMark), this.restore(frame);
  }
  rollbackWithEvents(frame) {
    return this.close(frame), this.unwind(frame.undoMark), this.restore(frame), frame.output ?? emptyOutputBuffer;
  }
  replay(events) {
    if (!hasEvents(events))
      return;
    let frame = this.currentFrame();
    if (frame) {
      this.appendOutput(this.outputFor(frame), events);
      return;
    }
    this.flush(events);
  }
  set(target, key, value) {
    this.willSet(target, key), target[key] = value;
  }
  remove(target, key) {
    this.willSet(target, key), delete target[key];
  }
  append(target, value) {
    this.willAppend(target), target.push(value);
  }
  pop(target) {
    return this.willMutateTail(target, 1), target.pop();
  }
  truncate(target, length) {
    if (length < target.length)
      this.willMutateTail(target, target.length - length);
    else
      this.willAppend(target);
    target.length = length;
  }
  modify(target, key, f) {
    let [result, next] = f(target[key]);
    return this.set(target, key, next), result;
  }
  willAppend(target) {
    if (!this.active)
      return;
    this.undoLog.push({
      _tag: "ArrayLength",
      target,
      length: target.length
    });
  }
  willMutateTail(target, count) {
    if (!this.active)
      return;
    let start = Math.max(0, target.length - count);
    this.undoLog.push({
      _tag: "ArrayTail",
      target,
      start,
      values: target.slice(start)
    });
  }
  willSet(target, key) {
    if (!this.active)
      return;
    let record = target;
    this.undoLog.push({
      _tag: "Property",
      target: record,
      key,
      had: Object.prototype.hasOwnProperty.call(record, key),
      value: record[key]
    });
  }
  captureCallbacks() {
    let captured = !1;
    for (let name of parserCallbackNames) {
      let callback = this.options[name];
      if (!callback)
        continue;
      captured = !0, this.callbacks[name] = callback, this.callbackWrappers[name] = (...args) => {
        this.emit({
          name,
          args
        });
      };
    }
    return captured;
  }
  activateCallbacks() {
    for (let name of parserCallbackNames) {
      let callback = this.callbackWrappers[name];
      if (callback)
        this.options[name] = callback;
    }
  }
  deactivateCallbacks() {
    for (let name of parserCallbackNames) {
      let callback = this.callbacks[name];
      if (callback)
        this.options[name] = callback;
    }
  }
  emit(event) {
    let frame = this.currentFrame();
    if (!frame) {
      this.invoke(event);
      return;
    }
    let segments = this.outputFor(frame).segments, tail = segments[segments.length - 1];
    if (Array.isArray(tail))
      tail.push(event);
    else
      segments.push([event]);
  }
  appendOutput(target, output) {
    if (hasEvents(output))
      target.segments.push(output);
  }
  outputFor(frame) {
    return frame.output ??= makeOutputBuffer();
  }
  flush(output) {
    let work = [];
    for (let i = output.segments.length - 1;i >= 0; i--)
      work.push(output.segments[i]);
    while (work.length > 0) {
      let segment = work.pop();
      if (Array.isArray(segment)) {
        for (let event of segment)
          this.invoke(event);
        continue;
      }
      for (let i = segment.segments.length - 1;i >= 0; i--)
        work.push(segment.segments[i]);
    }
  }
  invoke(event) {
    this.callbacks[event.name]?.apply(this.options, event.args);
  }
  currentFrame() {
    return this.frames[this.frames.length - 1];
  }
  close(frame) {
    if (this.currentFrame() !== frame || frame.depth !== this.frames.length - 1)
      throw Error("Parse effect scopes must be closed in order");
    if (this.frames.pop(), this.frames.length === 0 && this.hasCallbacks)
      this.deactivateCallbacks();
  }
  restore(frame) {
    if (this.state)
      this.state.restore(frame.checkpoint);
  }
  unwind(mark) {
    for (let i = this.undoLog.length - 1;i >= mark; i--) {
      let entry = this.undoLog[i];
      switch (entry._tag) {
        case "ArrayLength":
          if (entry.target.length < entry.length)
            throw Error("A parse effect shortened an append-only array");
          entry.target.length = entry.length;
          break;
        case "ArrayTail":
          entry.target.length = entry.start;
          for (let value of entry.values)
            entry.target.push(value);
          break;
        case "Property":
          if (entry.had)
            entry.target[entry.key] = entry.value;
          else
            delete entry.target[entry.key];
          break;
      }
    }
    this.undoLog.length = mark;
  }
};
function restoreArrayMark(value, length, description) {
  if (value.length === length)
    return value;
  if (value.length < length)
    throw Error(`A parse branch shortened the ${description} below its checkpoint`);
  return value.length = length, value;
}
function captureParserCheckpoint(parser) {
  return {
    lookahead: parser.getCurLookaheadState(),
    context: parser.context,
    contextLength: parser.context.length,
    scopeStack: parser.scopeStack,
    scopeStackLength: parser.scopeStack.length,
    importsStack: parser.importsStack,
    importsStackLength: parser.importsStack.length,
    labels: parser.labels,
    labelsLength: parser.labels.length,
    privateNameStack: parser.privateNameStack,
    privateNameStackLength: parser.privateNameStack.length,
    decoratorStack: parser.decoratorStack,
    decoratorStackLength: parser.decoratorStack.length,
    strict: parser.strict,
    potentialArrowAt: parser.potentialArrowAt,
    potentialArrowInForAwait: parser.potentialArrowInForAwait,
    yieldPos: parser.yieldPos,
    awaitPos: parser.awaitPos,
    awaitIdentPos: parser.awaitIdentPos,
    preValue: parser.preValue,
    preToken: parser.preToken,
    isLookahead: parser.isLookahead,
    isAmbientContext: parser.isAmbientContext,
    inAbstractClass: parser.inAbstractClass,
    inType: parser.inType,
    inDisallowConditionalTypesContext: parser.inDisallowConditionalTypesContext,
    maybeInArrowParameters: parser.maybeInArrowParameters,
    shouldParseArrowReturnType: parser.shouldParseArrowReturnType,
    shouldParseAsyncArrowReturnType: parser.shouldParseAsyncArrowReturnType,
    importOrExportOuterKind: parser.importOrExportOuterKind
  };
}
function restoreParserCheckpoint(parser, state) {
  parser.setLookaheadTokenState(state.lookahead), parser.context = restoreArrayMark(state.context, state.contextLength, "token context stack"), parser.scopeStack = restoreArrayMark(state.scopeStack, state.scopeStackLength, "scope stack"), parser.importsStack = restoreArrayMark(state.importsStack, state.importsStackLength, "import stack"), parser.labels = restoreArrayMark(state.labels, state.labelsLength, "label stack"), parser.privateNameStack = restoreArrayMark(state.privateNameStack, state.privateNameStackLength, "private-name stack"), parser.decoratorStack = restoreArrayMark(state.decoratorStack, state.decoratorStackLength, "decorator stack"), parser.strict = state.strict, parser.potentialArrowAt = state.potentialArrowAt, parser.potentialArrowInForAwait = state.potentialArrowInForAwait, parser.yieldPos = state.yieldPos, parser.awaitPos = state.awaitPos, parser.awaitIdentPos = state.awaitIdentPos, parser.regexpState = null, parser.preValue = state.preValue, parser.preToken = state.preToken, parser.isLookahead = state.isLookahead, parser.isAmbientContext = state.isAmbientContext, parser.inAbstractClass = state.inAbstractClass, parser.inType = state.inType, parser.inDisallowConditionalTypesContext = state.inDisallowConditionalTypesContext, parser.maybeInArrowParameters = state.maybeInArrowParameters, parser.shouldParseArrowReturnType = state.shouldParseArrowReturnType, parser.shouldParseAsyncArrowReturnType = state.shouldParseAsyncArrowReturnType, parser.importOrExportOuterKind = state.importOrExportOuterKind;
}
function createParserStateAdapter(parser) {
  return {
    capture: () => captureParserCheckpoint(parser),
    restore: (state) => restoreParserCheckpoint(parser, state)
  };
}
function adaptParser(Parser, config) {
  let { acornTokenTypes: tt, typeScriptTokenTypes: tsTokTypes, scope: scopeFlags } = config, varScopeFlags = scopeFlags.SCOPE_TOP | scopeFlags.SCOPE_FUNCTION | scopeFlags.SCOPE_CLASS_STATIC_BLOCK;
  return class extends Parser {
    constructor(options, input, startPos) {
      super(options, input, startPos);
      this.parseEffects = new ParseEffects(this.options, createParserStateAdapter(this));
    }
    overrideContext(context) {
      if (this.curContext() !== context)
        this.parseEffects?.willMutateTail(this.context, 1);
      return super.overrideContext(context);
    }
    takeDecorators(node) {
      let index = this.decoratorStack.length - 1;
      if (this.decoratorStack[index].length > 0)
        this.parseEffects?.willSet(this.decoratorStack, String(index));
      return super.takeDecorators(node);
    }
    parseDecorators(allowExport) {
      let decorators = this.decoratorStack[this.decoratorStack.length - 1];
      return this.parseEffects?.willAppend(decorators), super.parseDecorators(allowExport);
    }
    parseDecorator() {
      return this.parseEffects?.willAppend(this.decoratorStack), super.parseDecorator();
    }
    parseIdentNode() {
      if ((this.type.keyword === "class" || this.type.keyword === "function") && (this.lastTokEnd !== this.lastTokStart + 1 || this.input.charCodeAt(this.lastTokStart) !== 46))
        this.parseEffects?.willMutateTail(this.context, 1);
      return super.parseIdentNode();
    }
    parseLabeledStatement(node, maybeName, expr, context) {
      for (let i = this.labels.length - 1;i >= 0; i--) {
        let label = this.labels[i];
        if (label.statementStart !== node.start)
          break;
        this.parseEffects?.willSet(label, "statementStart"), this.parseEffects?.willSet(label, "kind");
      }
      return this.parseEffects?.willAppend(this.labels), super.parseLabeledStatement(node, maybeName, expr, context);
    }
    enterClassBody() {
      return this.parseEffects?.willAppend(this.privateNameStack), super.enterClassBody();
    }
    exitClassBody() {
      let parent = this.privateNameStack[this.privateNameStack.length - 2];
      if (parent)
        this.parseEffects?.willAppend(parent.used);
      return this.parseEffects?.willMutateTail(this.privateNameStack, 1), super.exitClassBody();
    }
    parsePrivateIdent() {
      if (this.options.checkPrivateFields && this.privateNameStack.length > 0) {
        let privateNames = this.privateNameStack[this.privateNameStack.length - 1];
        this.parseEffects?.willAppend(privateNames.used);
      }
      return super.parsePrivateIdent();
    }
    parseClassField(field) {
      return this.parseEffects?.willSet(this.currentThisScope(), "inClassFieldInit"), super.parseClassField(field);
    }
    updateContext(prevType) {
      let { type } = this;
      if (type === tt.parenR || type === tt.braceR || type === tt.braceL || type === tt.dollarBraceL || type === tt.parenL || type === tt._function || type === tt._class || type === tt.colon || type === tt.backQuote || type === tt.star || type === tsTokTypes.jsxTagStart || type === tsTokTypes.jsxTagEnd || type === tt.slash && prevType === tsTokTypes.jsxTagStart)
        this.parseEffects?.willMutateTail(this.context, 2);
      return super.updateContext(prevType);
    }
    enterScope(flags) {
      return this.parseEffects?.willAppend(this.scopeStack), super.enterScope(flags);
    }
    exitScope() {
      return this.parseEffects?.willMutateTail(this.scopeStack, 1), super.exitScope();
    }
    declareName(name, bindingType, pos) {
      let effects = this.parseEffects;
      if (effects?.active)
        if (bindingType === scopeFlags.BIND_LEXICAL) {
          let scope = this.currentScope();
          if (effects.willAppend(scope.lexical), this.inModule && scope.flags & scopeFlags.SCOPE_TOP)
            effects.willSet(this.undefinedExports, name);
        } else if (bindingType === scopeFlags.BIND_SIMPLE_CATCH)
          effects.willAppend(this.currentScope().lexical);
        else if (bindingType === scopeFlags.BIND_FUNCTION)
          effects.willAppend(this.currentScope().functions);
        else
          for (let i = this.scopeStack.length - 1;i >= 0; i--) {
            let scope = this.scopeStack[i];
            if (effects.willAppend(scope.var), this.inModule && scope.flags & scopeFlags.SCOPE_TOP)
              effects.willSet(this.undefinedExports, name);
            if (scope.flags & varScopeFlags)
              break;
          }
      return super.declareName(name, bindingType, pos);
    }
    checkLocalExport(id) {
      return this.parseEffects?.willSet(this.undefinedExports, id.name), super.checkLocalExport(id);
    }
  };
}
var skipWhiteSpace = /(?:\s|\/\/.*|\/\*[^]*?\*\/)*/g;
function assert(x) {
  if (!x)
    throw Error("Assert fail");
}
function tsIsClassAccessor(modifier) {
  return modifier === "accessor";
}
function tsIsVarianceAnnotations(modifier) {
  return modifier === "in" || modifier === "out";
}
var FUNC_STATEMENT2 = 1, FUNC_HANGING_STATEMENT2 = 2, FUNC_NULLABLE_ID2 = 4, acornScope = {
  SCOPE_TOP: 1,
  SCOPE_FUNCTION: 2,
  SCOPE_ASYNC: 4,
  SCOPE_GENERATOR: 8,
  SCOPE_ARROW: 16,
  SCOPE_SIMPLE_CATCH: 32,
  SCOPE_SUPER: 64,
  SCOPE_DIRECT_SUPER: 128,
  SCOPE_CLASS_STATIC_BLOCK: 256,
  SCOPE_VAR: 256,
  BIND_NONE: 0,
  BIND_VAR: 1,
  BIND_LEXICAL: 2,
  BIND_FUNCTION: 3,
  BIND_SIMPLE_CATCH: 4,
  BIND_OUTSIDE: 5,
  BIND_TS_TYPE: 6,
  BIND_TS_INTERFACE: 7,
  BIND_TS_NAMESPACE: 1032,
  BIND_FLAGS_TS_EXPORT_ONLY: 1024,
  BIND_FLAGS_TS_IMPORT: 4096,
  BIND_FLAGS_TS_ENUM: 256,
  BIND_FLAGS_TS_CONST_ENUM: 512,
  BIND_TS_ENUM: 258,
  BIND_TS_CONST_ENUM: 770,
  BIND_FLAGS_CLASS: 128
};
function functionFlags2(async, generator) {
  return acornScope.SCOPE_FUNCTION | (async ? acornScope.SCOPE_ASYNC : 0) | (generator ? acornScope.SCOPE_GENERATOR : 0);
}
function isPossiblyLiteralEnum(expression) {
  if (expression.type !== "MemberExpression")
    return !1;
  let { computed, property } = expression;
  if (computed && (property.type !== "TemplateLiteral" || property.expressions.length > 0))
    return !1;
  return isUncomputedMemberExpressionChain(expression.object);
}
function isAmbientNumericUnaryExpression(expression) {
  return expression.type === "UnaryExpression" && (expression.operator === "-" || expression.operator === "+") && expression.argument.type === "Literal" && (typeof expression.argument.value === "number" || typeof expression.argument.value === "bigint");
}
function isUncomputedMemberExpressionChain(expression) {
  if (expression.type === "Identifier")
    return !0;
  if (expression.type !== "MemberExpression")
    return !1;
  if (expression.computed)
    return !1;
  return isUncomputedMemberExpressionChain(expression.object);
}
function tsIsAccessModifier(modifier) {
  return modifier === "private" || modifier === "public" || modifier === "protected";
}
function tokenCanStartExpression(token) {
  return Boolean(token.startsExpr);
}
function nonNull(x) {
  if (x == null)
    throw Error(`Unexpected ${x} value.`);
  return x;
}
function keywordTypeFromName(value) {
  switch (value) {
    case "any":
      return "TSAnyKeyword";
    case "boolean":
      return "TSBooleanKeyword";
    case "bigint":
      return "TSBigIntKeyword";
    case "never":
      return "TSNeverKeyword";
    case "number":
      return "TSNumberKeyword";
    case "object":
      return "TSObjectKeyword";
    case "string":
      return "TSStringKeyword";
    case "symbol":
      return "TSSymbolKeyword";
    case "undefined":
      return "TSUndefinedKeyword";
    case "unknown":
      return "TSUnknownKeyword";
    default:
      return;
  }
}
function tsPlugin(options) {
  let { dts = !1 } = options || {}, disallowAmbiguousJSXLike = !!options?.jsx;
  return function(Parser) {
    let _acorn = Parser.acorn || exports_acorn, acornTypeScript = generateAcornTypeScript(_acorn), { tokTypes: tt, keywordTypes, isIdentifierStart, lineBreak, isNewLine, tokContexts, isIdentifierChar } = _acorn, {
      tokTypes,
      tokContexts: tsTokContexts,
      keywordsRegExp,
      tokenIsLiteralPropertyName,
      tokenIsTemplate,
      tokenIsTSDeclarationStart,
      tokenIsIdentifier,
      tokenIsKeywordOrIdentifier,
      tokenIsTSTypeOperator
    } = acornTypeScript;
    function nextLineBreak(code, from, end = code.length) {
      for (let i = from;i < end; i++) {
        let next = code.charCodeAt(i);
        if (isNewLine(next))
          return i < end - 1 && next === 13 && code.charCodeAt(i + 1) === 10 ? i + 2 : i + 1;
      }
      return -1;
    }
    if (Parser = generateParseDecorators(Parser, acornTypeScript, _acorn), options?.jsx)
      Parser = generateJsxParser(_acorn, acornTypeScript, Parser, typeof options.jsx === "boolean" ? {} : options.jsx);
    Parser = generateParseImportAssertions(Parser, acornTypeScript, _acorn);
    let EffectParser = adaptParser(Parser, {
      acornTokenTypes: tt,
      typeScriptTokenTypes: tokTypes,
      scope: acornScope
    });

    class TypeScriptParser extends EffectParser {
      constructor(options2, input, startPos) {
        super(options2, input, startPos);
        this.preValue = null, this.preToken = null, this.isLookahead = !1, this.isAmbientContext = !1, this.inAbstractClass = !1, this.inType = !1, this.inDisallowConditionalTypesContext = !1, this.maybeInArrowParameters = !1, this.shouldParseArrowReturnType = void 0, this.shouldParseAsyncArrowReturnType = void 0, this.decoratorStack = [[]], this.importsStack = [[]], this.importOrExportOuterKind = void 0, this.tsParseConstModifier = (node) => {
          this.tsParseModifiers({
            modified: node,
            allowedModifiers: ["const"],
            disallowedModifiers: ["in", "out"],
            errorTemplate: TypeScriptError.InvalidModifierOnTypeParameterPositions
          });
        }, this.ecmaVersion = this.options.ecmaVersion;
      }
      static get acornTypeScript() {
        return acornTypeScript;
      }
      get acornTypeScript() {
        return acornTypeScript;
      }
      getTokenFromCodeInType(code) {
        if (code === 62)
          return this.finishOp(tt.relational, 1);
        if (code === 60)
          return this.finishOp(tt.relational, 1);
        return super.getTokenFromCode(code);
      }
      readToken(code) {
        if (!this.inType) {
          let context = this.curContext();
          if (context === tsTokContexts.tc_expr)
            return this.jsx_readToken();
          if (context === tsTokContexts.tc_oTag || context === tsTokContexts.tc_cTag) {
            if (isIdentifierStart(code))
              return this.jsx_readWord();
            if (code == 62)
              return ++this.pos, this.finishToken(tokTypes.jsxTagEnd);
            if ((code === 34 || code === 39) && context == tsTokContexts.tc_oTag)
              return this.jsx_readString(code);
          }
          if (code === 60 && this.exprAllowed && this.input.charCodeAt(this.pos + 1) !== 33)
            if (++this.pos, options?.jsx)
              return this.finishToken(tokTypes.jsxTagStart);
            else
              return this.finishToken(tt.relational, "<");
        }
        return super.readToken(code);
      }
      getTokenFromCode(code) {
        if (this.inType)
          return this.getTokenFromCodeInType(code);
        if (code === 64)
          return ++this.pos, this.finishToken(tokTypes.at);
        return super.getTokenFromCode(code);
      }
      isAbstractClass() {
        return this.ts_isContextual(tokTypes.abstract) && this.lookahead().type === tt._class;
      }
      isDeclareClass() {
        if (!this.ts_isContextual(tokTypes.declare))
          return !1;
        let afterDeclare = this.nextTokenStart();
        if (this.isUnparsedContextual(afterDeclare, "class"))
          return !0;
        if (!this.isUnparsedContextual(afterDeclare, "abstract"))
          return !1;
        let afterAbstract = this.nextTokenStartSince(afterDeclare + 8);
        return this.isUnparsedContextual(afterAbstract, "class");
      }
      finishNode(node, type) {
        if (node.type !== "" && node.end !== 0)
          return node;
        return super.finishNode(node, type);
      }
      tryParse(fn) {
        let abortSignal = {}, frame = this.beginParseEffectScope(), node;
        try {
          node = fn(() => {
            throw abortSignal;
          });
        } catch (error) {
          let aborted = error === abortSignal;
          if (!aborted && !(error instanceof SyntaxError))
            throw this.parseEffects.rollback(frame), error;
          let failState = {
            events: this.parseEffects.rollbackWithEvents(frame),
            selected: !1
          };
          return aborted ? { node: null, error: null, thrown: !1, aborted: !0, failState } : {
            node: null,
            error,
            thrown: !0,
            aborted: !1,
            failState
          };
        }
        return this.parseEffects.commit(frame), {
          node,
          error: null,
          thrown: !1,
          aborted: !1,
          failState: null
        };
      }
      setOptionalParametersError(refExpressionErrors, resultError) {
        refExpressionErrors.optionalParametersLoc = resultError?.loc ?? this.startLoc;
      }
      reScan_lt_gt() {
        if (this.type === tt.relational)
          this.pos -= 1, this.readToken_lt_gt(this.fullCharCodeAtPos());
      }
      reScan_lt() {
        let { type } = this;
        if (type === tt.bitShift)
          return this.pos -= 2, this.finishOp(tt.relational, 1), tt.relational;
        return type;
      }
      resetEndLocation(node, endPos = this.lastTokEnd, endLoc = this.lastTokEndLoc) {
        if (node.end = endPos, node.loc.end = endLoc, this.options.ranges)
          node.range[1] = endPos;
      }
      startNodeAtNode(type) {
        return super.startNodeAt(type.start, type.loc.start);
      }
      nextTokenStart() {
        return this.nextTokenStartSince(this.pos);
      }
      tsHasSomeModifiers(member, modifiers) {
        return modifiers.some((modifier) => {
          if (tsIsAccessModifier(modifier))
            return member.accessibility === modifier;
          return !!member[modifier];
        });
      }
      tsIsStartOfStaticBlocks() {
        return this.isContextual("static") && this.lookaheadCharCode() === 123;
      }
      tsCheckForInvalidTypeCasts(items) {
        items.forEach((node) => {
          if (node?.type === "TSTypeCastExpression")
            this.raise(node.typeAnnotation.start, TypeScriptError.UnexpectedTypeAnnotation);
        });
      }
      atPossibleAsyncArrow(base) {
        return base.type === "Identifier" && base.name === "async" && this.lastTokEnd === base.end && !this.canInsertSemicolon() && base.end - base.start === 5 && base.start === this.potentialArrowAt;
      }
      tsIsIdentifier() {
        return tokenIsIdentifier(this.type);
      }
      tsTryParseTypeOrTypePredicateAnnotation() {
        return this.match(tt.colon) ? this.tsParseTypeOrTypePredicateAnnotation(tt.colon) : void 0;
      }
      tsTryParseGenericAsyncArrowFunction(startPos, startLoc, forInit) {
        if (!this.tsMatchLeftRelational())
          return;
        let oldMaybeInArrowParameters = this.maybeInArrowParameters;
        this.maybeInArrowParameters = !0;
        let res = this.tsTryParseAndCatch(() => {
          let node = this.startNodeAt(startPos, startLoc);
          return node.typeParameters = this.tsParseTypeParameters(this.tsParseConstModifier), super.parseFunctionParams(node), node.returnType = this.tsTryParseTypeOrTypePredicateAnnotation(), this.expect(tt.arrow), node;
        });
        if (this.maybeInArrowParameters = oldMaybeInArrowParameters, !res)
          return;
        return this.parseArrowExpression(res, res.params, !0, forInit);
      }
      tsParseTypeArgumentsInExpression() {
        if (this.reScan_lt() !== tt.relational)
          return;
        return this.tsParseTypeArguments(!0);
      }
      tsInNoContext(cb) {
        let oldContext = this.context;
        this.context = [oldContext[0]];
        try {
          return cb();
        } finally {
          this.context = oldContext;
        }
      }
      tsTryParseTypeAnnotation() {
        return this.match(tt.colon) ? this.tsParseTypeAnnotation() : void 0;
      }
      isUnparsedContextual(nameStart, name) {
        let nameEnd = nameStart + name.length;
        if (this.input.slice(nameStart, nameEnd) === name) {
          let nextCh = this.input.charCodeAt(nameEnd);
          return !(isIdentifierChar(nextCh) || (nextCh & 64512) === 55296);
        }
        return !1;
      }
      isAbstractConstructorSignature() {
        return this.ts_isContextual(tokTypes.abstract) && this.lookahead().type === tt._new;
      }
      nextTokenStartSince(pos) {
        return skipWhiteSpace.lastIndex = pos, skipWhiteSpace.test(this.input) ? skipWhiteSpace.lastIndex : pos;
      }
      lookaheadCharCode() {
        return this.input.charCodeAt(this.nextTokenStart());
      }
      createLookaheadState() {
        this.value = null, this.context = [this.curContext()];
      }
      getCurLookaheadState() {
        return {
          endLoc: this.endLoc,
          lastTokEnd: this.lastTokEnd,
          lastTokStart: this.lastTokStart,
          lastTokStartLoc: this.lastTokStartLoc,
          pos: this.pos,
          value: this.value,
          type: this.type,
          exprAllowed: this.exprAllowed,
          start: this.start,
          end: this.end,
          context: this.context,
          startLoc: this.startLoc,
          lastTokEndLoc: this.lastTokEndLoc,
          curLine: this.curLine,
          lineStart: this.lineStart,
          containsEsc: this.containsEsc
        };
      }
      setLookaheadTokenState(state) {
        this.pos = state.pos, this.value = state.value, this.exprAllowed = state.exprAllowed, this.endLoc = state.endLoc, this.lastTokEnd = state.lastTokEnd, this.lastTokStart = state.lastTokStart, this.lastTokStartLoc = state.lastTokStartLoc, this.type = state.type, this.start = state.start, this.end = state.end, this.startLoc = state.startLoc, this.lastTokEndLoc = state.lastTokEndLoc, this.curLine = state.curLine, this.lineStart = state.lineStart, this.containsEsc = state.containsEsc;
      }
      setLookaheadState(state) {
        this.setLookaheadTokenState(state), this.context = state.context && state.context.slice();
      }
      beginParseEffectScope() {
        return this.parseEffects.begin();
      }
      selectTryParseResult(result) {
        let failedBranch = result.failState;
        if (!failedBranch)
          return;
        if (failedBranch.selected)
          throw Error("A parse branch result can only be selected once");
        failedBranch.selected = !0, this.parseEffects.replay(failedBranch.events);
      }
      tsLookAhead(f) {
        let frame = this.beginParseEffectScope();
        try {
          return f();
        } finally {
          this.parseEffects.rollback(frame);
        }
      }
      lookahead(number) {
        let oldState = this.getCurLookaheadState(), oldContext = this.context, oldPreValue = this.preValue, oldPreToken = this.preToken, oldIsLookahead = this.isLookahead;
        try {
          if (this.createLookaheadState(), this.isLookahead = !0, number !== void 0)
            for (let i = 0;i < number; i++)
              this.nextToken();
          else
            this.nextToken();
          return this.getCurLookaheadState();
        } finally {
          this.setLookaheadTokenState(oldState), this.context = oldContext, this.preValue = oldPreValue, this.preToken = oldPreToken, this.isLookahead = oldIsLookahead;
        }
      }
      readWord() {
        let word = this.readWord1(), type = tt.name;
        if (this.keywords.test(word))
          type = keywordTypes[word];
        else if (new RegExp(keywordsRegExp).test(word))
          type = tokTypes[word];
        return this.finishToken(type, word);
      }
      skipBlockComment() {
        let startLoc;
        if (!this.isLookahead)
          startLoc = this.options.onComment && this.curPosition();
        let start = this.pos, end = this.input.indexOf("*/", this.pos += 2);
        if (end === -1)
          this.raise(this.pos - 2, "Unterminated comment");
        if (this.pos = end + 2, this.options.locations)
          for (let nextBreak, pos = start;(nextBreak = nextLineBreak(this.input, pos, this.pos)) > -1; )
            ++this.curLine, pos = this.lineStart = nextBreak;
        if (this.isLookahead)
          return;
        if (this.options.onComment)
          this.options.onComment(!0, this.input.slice(start + 2, end), start, this.pos, startLoc, this.curPosition());
      }
      skipLineComment(startSkip) {
        let start = this.pos, startLoc;
        if (!this.isLookahead)
          startLoc = this.options.onComment && this.curPosition();
        let ch = this.input.charCodeAt(this.pos += startSkip);
        while (this.pos < this.input.length && !isNewLine(ch))
          ch = this.input.charCodeAt(++this.pos);
        if (this.isLookahead)
          return;
        if (this.options.onComment)
          this.options.onComment(!1, this.input.slice(start + startSkip, this.pos), start, this.pos, startLoc, this.curPosition());
      }
      finishToken(type, val) {
        if (this.preValue = this.value, this.preToken = this.type, this.end = this.pos, this.options.locations)
          this.endLoc = this.curPosition();
        let prevType = this.type;
        if (this.type = type, this.value = val, !this.isLookahead)
          this.updateContext(prevType);
      }
      resetStartLocation(node, start, startLoc) {
        if (node.start = start, node.loc.start = startLoc, this.options.ranges)
          node.range[0] = start;
      }
      isLineTerminator() {
        return this.eat(tt.semi) || super.canInsertSemicolon();
      }
      hasFollowingLineBreak() {
        return skipWhiteSpaceToLineBreak.lastIndex = this.end, skipWhiteSpaceToLineBreak.test(this.input);
      }
      addExtra(node, key, value, enumerable = !0) {
        if (!node)
          return;
        let extra = node.extra = node.extra || {};
        if (enumerable)
          extra[key] = value;
        else
          Object.defineProperty(extra, key, { enumerable, value });
      }
      isLiteralPropertyName() {
        return tokenIsLiteralPropertyName(this.type);
      }
      hasPrecedingLineBreak() {
        return lineBreak.test(this.input.slice(this.lastTokEnd, this.start));
      }
      createIdentifier(node, name) {
        return node.name = name, this.finishNode(node, "Identifier");
      }
      resetStartLocationFromNode(node, locationNode) {
        this.resetStartLocation(node, locationNode.start, locationNode.loc.start);
      }
      isThisParam(param) {
        return param.type === "Identifier" && param.name === "this";
      }
      isLookaheadContextual(name) {
        let next = this.nextTokenStart();
        return this.isUnparsedContextual(next, name);
      }
      ts_type_isContextual(type, token) {
        return type === token && !this.containsEsc;
      }
      ts_isContextual(token) {
        return this.type === token && !this.containsEsc;
      }
      ts_isContextualWithState(state, token) {
        return state.type === token && !state.containsEsc;
      }
      isContextualWithState(keyword, state) {
        return state.type === tt.name && state.value === keyword && !state.containsEsc;
      }
      tsIsStartOfMappedType() {
        if (this.next(), this.eat(tt.plusMin))
          return this.ts_isContextual(tokTypes.readonly);
        if (this.ts_isContextual(tokTypes.readonly))
          this.next();
        if (!this.match(tt.bracketL))
          return !1;
        if (this.next(), !this.tsIsIdentifier())
          return !1;
        return this.next(), this.match(tt._in);
      }
      tsInDisallowConditionalTypesContext(cb) {
        let oldInDisallowConditionalTypesContext = this.inDisallowConditionalTypesContext;
        this.inDisallowConditionalTypesContext = !0;
        try {
          return cb();
        } finally {
          this.inDisallowConditionalTypesContext = oldInDisallowConditionalTypesContext;
        }
      }
      tsTryParseType() {
        return this.tsEatThenParseType(tt.colon);
      }
      match(type) {
        return this.type === type;
      }
      matchJsx(type) {
        return this.type === acornTypeScript.tokTypes[type];
      }
      ts_eatWithState(type, nextCount, state) {
        let targetType = state.type;
        if (type === targetType) {
          for (let i = 0;i < nextCount; i++)
            this.next();
          return !0;
        } else
          return !1;
      }
      ts_eatContextualWithState(name, nextCount, state) {
        if (keywordsRegExp.test(name)) {
          if (this.ts_isContextualWithState(state, tokTypes[name])) {
            for (let i = 0;i < nextCount; i++)
              this.next();
            return !0;
          }
          return !1;
        } else {
          if (!this.isContextualWithState(name, state))
            return !1;
          for (let i = 0;i < nextCount; i++)
            this.next();
          return !0;
        }
      }
      canHaveLeadingDecorator() {
        return this.match(tt._class) || this.isAbstractClass() || this.isDeclareClass();
      }
      eatContextual(name) {
        if (keywordsRegExp.test(name)) {
          if (this.ts_isContextual(tokTypes[name]))
            return this.next(), !0;
          return !1;
        } else
          return super.eatContextual(name);
      }
      tsIsExternalModuleReference() {
        return this.isContextual("require") && this.lookaheadCharCode() === 40;
      }
      tsParseExternalModuleReference() {
        let node = this.startNode();
        if (this.expectContextual("require"), this.expect(tt.parenL), !this.match(tt.string))
          this.unexpected();
        return node.expression = this.parseExprAtom(), this.expect(tt.parenR), this.finishNode(node, "TSExternalModuleReference");
      }
      tsParseEntityName(allowReservedWords = !0) {
        let entity = this.parseIdent(allowReservedWords);
        while (this.eat(tt.dot)) {
          let node = this.startNodeAtNode(entity);
          node.left = entity, node.right = this.parseIdent(allowReservedWords), entity = this.finishNode(node, "TSQualifiedName");
        }
        return entity;
      }
      tsParseEnumMember() {
        let node = this.startNode();
        if (node.id = this.match(tt.string) ? this.parseLiteral(this.value) : this.parseIdent(!0), this.eat(tt.eq))
          node.initializer = this.parseMaybeAssign();
        return this.finishNode(node, "TSEnumMember");
      }
      tsParseEnumDeclaration(node, properties = {}) {
        if (properties.const)
          node.const = !0;
        if (properties.declare)
          node.declare = !0;
        this.expectContextual("enum"), node.id = this.parseIdent();
        let bindingType = properties.const ? acornScope.BIND_TS_CONST_ENUM : acornScope.BIND_TS_ENUM;
        return this.checkLValSimple(node.id, bindingType), this.expect(tt.braceL), node.members = this.tsParseDelimitedList("EnumMembers", this.tsParseEnumMember.bind(this)), this.expect(tt.braceR), this.finishNode(node, "TSEnumDeclaration");
      }
      tsParseModuleBlock() {
        let node = this.startNode();
        this.enterScope(TS_SCOPE_OTHER), this.expect(tt.braceL), node.body = [];
        while (this.type !== tt.braceR) {
          let stmt = this.parseStatement(null, !0);
          node.body.push(stmt);
        }
        return this.next(), super.exitScope(), this.finishNode(node, "TSModuleBlock");
      }
      tsParseAmbientExternalModuleDeclaration(node) {
        if (this.ts_isContextual(tokTypes.global))
          node.global = !0, node.id = this.parseIdent();
        else if (this.match(tt.string))
          node.id = this.parseLiteral(this.value);
        else
          this.unexpected();
        if (this.match(tt.braceL))
          this.enterScope(TS_SCOPE_TS_MODULE), node.body = this.tsParseModuleBlock(), super.exitScope();
        else
          super.semicolon();
        return this.finishNode(node, "TSModuleDeclaration");
      }
      tsTryParseDeclare(nany) {
        if (this.isLineTerminator())
          return;
        let starttype = this.type, kind;
        if (this.isContextual("let"))
          starttype = tt._var, kind = "let";
        return this.tsInAmbientContext(() => {
          if (starttype === tt._function)
            return nany.declare = !0, this.parseFunctionStatement(nany, !1, !0);
          if (starttype === tt._class)
            return nany.declare = !0, this.parseClass(nany, !0);
          if (starttype === tokTypes.enum)
            return this.tsParseEnumDeclaration(nany, { declare: !0 });
          if (starttype === tokTypes.global)
            return this.tsParseAmbientExternalModuleDeclaration(nany);
          if (starttype === tt._const || starttype === tt._var) {
            if (!this.match(tt._const) || !this.isLookaheadContextual("enum"))
              return nany.declare = !0, this.parseVarStatement(nany, kind || this.value, !0);
            return this.expect(tt._const), this.tsParseEnumDeclaration(nany, {
              const: !0,
              declare: !0
            });
          }
          if (starttype === tokTypes.interface) {
            let result = this.tsParseInterfaceDeclaration(nany, {
              declare: !0
            });
            if (result)
              return result;
          }
          if (tokenIsIdentifier(starttype))
            return this.tsParseDeclaration(nany, this.value, !0);
        });
      }
      tsIsListTerminator(kind) {
        switch (kind) {
          case "EnumMembers":
          case "TypeMembers":
            return this.match(tt.braceR);
          case "HeritageClauseElement":
            return this.match(tt.braceL);
          case "TupleElementTypes":
            return this.match(tt.bracketR);
          case "TypeParametersOrArguments":
            return this.tsMatchRightRelational();
        }
      }
      tsParseDelimitedListWorker(kind, parseElement, expectSuccess, refTrailingCommaPos) {
        let result = [], trailingCommaPos = -1;
        for (;; ) {
          if (this.tsIsListTerminator(kind))
            break;
          trailingCommaPos = -1;
          let element = parseElement();
          if (element == null)
            return;
          if (result.push(element), this.eat(tt.comma)) {
            trailingCommaPos = this.lastTokStart;
            continue;
          }
          if (this.tsIsListTerminator(kind))
            break;
          if (expectSuccess)
            this.expect(tt.comma);
          return;
        }
        if (refTrailingCommaPos)
          refTrailingCommaPos.value = trailingCommaPos;
        return result;
      }
      tsParseDelimitedList(kind, parseElement, refTrailingCommaPos) {
        return nonNull(this.tsParseDelimitedListWorker(kind, parseElement, !0, refTrailingCommaPos));
      }
      tsParseBracketedList(kind, parseElement, bracket, skipFirstToken, refTrailingCommaPos) {
        if (!skipFirstToken)
          if (bracket)
            this.expect(tt.bracketL);
          else
            this.expect(tt.relational);
        let result = this.tsParseDelimitedList(kind, parseElement, refTrailingCommaPos);
        if (bracket)
          this.expect(tt.bracketR);
        else
          this.expect(tt.relational);
        return result;
      }
      tsParseTypeParameterName() {
        return this.parseIdent().name;
      }
      tsEatThenParseType(token) {
        return !this.match(token) ? void 0 : this.tsNextThenParseType();
      }
      tsExpectThenParseType(token) {
        return this.tsDoThenParseType(() => this.expect(token));
      }
      tsNextThenParseType() {
        return this.tsDoThenParseType(() => this.next());
      }
      tsDoThenParseType(cb) {
        return this.tsInType(() => (cb(), this.tsParseType()));
      }
      tsSkipParameterStart() {
        if (tokenIsIdentifier(this.type) || this.match(tt._this))
          return this.next(), !0;
        if (this.match(tt.braceL))
          try {
            return this.parseObj(!0), !0;
          } catch {
            return !1;
          }
        if (this.match(tt.bracketL)) {
          this.next();
          try {
            return this.parseBindingList(tt.bracketR, !0, !0), !0;
          } catch {
            return !1;
          }
        }
        return !1;
      }
      tsIsUnambiguouslyStartOfFunctionType() {
        if (this.next(), this.match(tt.parenR) || this.match(tt.ellipsis))
          return !0;
        if (this.tsSkipParameterStart()) {
          if (this.match(tt.colon) || this.match(tt.comma) || this.match(tt.question) || this.match(tt.eq))
            return !0;
          if (this.match(tt.parenR)) {
            if (this.next(), this.match(tt.arrow))
              return !0;
          }
        }
        return !1;
      }
      tsIsStartOfFunctionType() {
        if (this.tsMatchLeftRelational())
          return !0;
        return this.match(tt.parenL) && this.tsLookAhead(this.tsIsUnambiguouslyStartOfFunctionType.bind(this));
      }
      tsInAllowConditionalTypesContext(cb) {
        let oldInDisallowConditionalTypesContext = this.inDisallowConditionalTypesContext;
        this.inDisallowConditionalTypesContext = !1;
        try {
          return cb();
        } finally {
          this.inDisallowConditionalTypesContext = oldInDisallowConditionalTypesContext;
        }
      }
      tsParseBindingListForSignature() {
        return super.parseBindingList(tt.parenR, !0, !0).map((pattern) => {
          if (pattern.type !== "Identifier" && pattern.type !== "RestElement" && pattern.type !== "ObjectPattern" && pattern.type !== "ArrayPattern")
            this.raise(pattern.start, TypeScriptError.UnsupportedSignatureParameterKind({ type: pattern.type }));
          return pattern;
        });
      }
      tsParseTypePredicateAsserts() {
        if (this.type !== tokTypes.asserts)
          return !1;
        let containsEsc = this.containsEsc;
        if (this.next(), !tokenIsIdentifier(this.type) && !this.match(tt._this))
          return !1;
        if (containsEsc)
          this.raise(this.lastTokStart, "Escape sequence in keyword asserts");
        return !0;
      }
      tsParseThisTypeNode() {
        let node = this.startNode();
        return this.next(), this.finishNode(node, "TSThisType");
      }
      tsParseTypeAnnotation(eatColon = !0, t = this.startNode()) {
        return this.tsInType(() => {
          if (eatColon)
            this.expect(tt.colon);
          t.typeAnnotation = this.tsParseType();
        }), this.finishNode(t, "TSTypeAnnotation");
      }
      tsParseThisTypePredicate(lhs) {
        this.next();
        let node = this.startNodeAtNode(lhs);
        return node.parameterName = lhs, node.typeAnnotation = this.tsParseTypeAnnotation(!1), node.asserts = !1, this.finishNode(node, "TSTypePredicate");
      }
      tsParseThisTypeOrThisTypePredicate() {
        let thisKeyword = this.tsParseThisTypeNode();
        if (this.isContextual("is") && !this.hasPrecedingLineBreak())
          return this.tsParseThisTypePredicate(thisKeyword);
        else
          return thisKeyword;
      }
      tsParseTypePredicatePrefix() {
        let id = this.parseIdent();
        if (this.isContextual("is") && !this.hasPrecedingLineBreak())
          return this.next(), id;
      }
      tsParseTypeOrTypePredicateAnnotation(returnToken) {
        return this.tsInType(() => {
          let t = this.startNode();
          this.expect(returnToken);
          let node = this.startNode(), typePredicateVariable = this.tsIsIdentifier() && this.tsTryParse(this.tsParseTypePredicatePrefix.bind(this));
          if (typePredicateVariable) {
            let type2 = this.tsParseTypeAnnotation(!1);
            return node.parameterName = typePredicateVariable, node.typeAnnotation = type2, node.asserts = !1, t.typeAnnotation = this.finishNode(node, "TSTypePredicate"), this.finishNode(t, "TSTypeAnnotation");
          }
          let asserts = !!this.tsTryParse(this.tsParseTypePredicateAsserts.bind(this));
          if (asserts && this.match(tt._this)) {
            let thisTypePredicate = this.tsParseThisTypeOrThisTypePredicate();
            if (thisTypePredicate.type === "TSThisType")
              node.parameterName = thisTypePredicate, node.asserts = !0, node.typeAnnotation = null, thisTypePredicate = this.finishNode(node, "TSTypePredicate");
            else
              this.resetStartLocationFromNode(thisTypePredicate, node), thisTypePredicate.asserts = !0;
            return t.typeAnnotation = thisTypePredicate, this.finishNode(t, "TSTypeAnnotation");
          }
          let assertedTypePredicateVariable = asserts && this.tsIsIdentifier() && this.tsTryParse(this.tsParseTypePredicatePrefix.bind(this));
          if (!assertedTypePredicateVariable) {
            if (!asserts)
              return this.tsParseTypeAnnotation(!1, t);
            return node.parameterName = this.parseIdent(), node.asserts = asserts, node.typeAnnotation = null, t.typeAnnotation = this.finishNode(node, "TSTypePredicate"), this.finishNode(t, "TSTypeAnnotation");
          }
          let type = this.tsParseTypeAnnotation(!1);
          return node.parameterName = assertedTypePredicateVariable, node.typeAnnotation = type, node.asserts = asserts, t.typeAnnotation = this.finishNode(node, "TSTypePredicate"), this.finishNode(t, "TSTypeAnnotation");
        });
      }
      tsFillSignature(returnToken, signature) {
        let returnTokenRequired = returnToken === tt.arrow, paramsKey = "parameters", returnTypeKey = "typeAnnotation";
        if (signature.typeParameters = this.tsTryParseTypeParameters(), this.expect(tt.parenL), signature.parameters = this.tsParseBindingListForSignature(), returnTokenRequired)
          signature.typeAnnotation = this.tsParseTypeOrTypePredicateAnnotation(returnToken);
        else if (this.match(returnToken))
          signature.typeAnnotation = this.tsParseTypeOrTypePredicateAnnotation(returnToken);
      }
      tsTryNextParseConstantContext() {
        if (this.lookahead().type !== tt._const)
          return null;
        this.next();
        let typeReference = this.tsParseTypeReference();
        if (typeReference.typeParameters || typeReference.typeArguments)
          this.raise(typeReference.typeName.start, TypeScriptError.CannotFindName({
            name: "const"
          }));
        return typeReference;
      }
      tsParseFunctionOrConstructorType(type, abstract) {
        let node = this.startNode();
        if (type === "TSConstructorType") {
          if (node.abstract = !!abstract, abstract)
            this.next();
          this.next();
        }
        return this.tsInAllowConditionalTypesContext(() => this.tsFillSignature(tt.arrow, node)), this.finishNode(node, type);
      }
      tsParseUnionOrIntersectionType(kind, parseConstituentType, operator) {
        let node = this.startNode(), hasLeadingOperator = this.eat(operator), types = [];
        do
          types.push(parseConstituentType());
        while (this.eat(operator));
        if (types.length === 1 && !hasLeadingOperator)
          return types[0];
        return node.types = types, this.finishNode(node, kind);
      }
      tsCheckTypeAnnotationForReadOnly(node) {
        switch (node.typeAnnotation.type) {
          case "TSTupleType":
          case "TSArrayType":
            return;
          default:
            this.raise(node.start, TypeScriptError.UnexpectedReadonly);
        }
      }
      tsParseTypeOperator() {
        let node = this.startNode(), operator = this.value;
        if (this.next(), node.operator = operator, node.typeAnnotation = this.tsParseTypeOperatorOrHigher(), operator === "readonly")
          this.tsCheckTypeAnnotationForReadOnly(node);
        return this.finishNode(node, "TSTypeOperator");
      }
      tsParseConstraintForInferType() {
        if (this.eat(tt._extends)) {
          let constraint = this.tsInDisallowConditionalTypesContext(() => this.tsParseType());
          if (this.inDisallowConditionalTypesContext || !this.match(tt.question))
            return constraint;
        }
      }
      tsParseInferType() {
        let node = this.startNode();
        this.expectContextual("infer");
        let typeParameter = this.startNode();
        return typeParameter.name = this.tsParseTypeParameterName(), typeParameter.constraint = this.tsTryParse(() => this.tsParseConstraintForInferType()), node.typeParameter = this.finishNode(typeParameter, "TSTypeParameter"), this.finishNode(node, "TSInferType");
      }
      tsParseLiteralTypeNode() {
        let node = this.startNode();
        return node.literal = (() => {
          switch (this.type) {
            case tt.num:
            case tt.string:
            case tt._true:
            case tt._false:
              return this.parseExprAtom();
            default:
              this.unexpected();
          }
        })(), this.finishNode(node, "TSLiteralType");
      }
      tsParseImportType() {
        let node = this.startNode();
        if (this.expect(tt._import), this.expect(tt.parenL), !this.match(tt.string))
          this.raise(this.start, TypeScriptError.UnsupportedImportTypeArgument);
        if (node.argument = this.parseExprAtom(), this.expect(tt.parenR), this.eat(tt.dot))
          node.qualifier = this.tsParseEntityName();
        if (this.tsMatchLeftRelational())
          node.typeArguments = this.tsParseTypeArguments();
        return this.finishNode(node, "TSImportType");
      }
      tsParseTypeQuery() {
        let node = this.startNode();
        if (this.expect(tt._typeof), this.match(tt._import))
          node.exprName = this.tsParseImportType();
        else
          node.exprName = this.tsParseEntityName();
        if (!this.hasPrecedingLineBreak() && this.tsMatchLeftRelational())
          node.typeArguments = this.tsParseTypeArguments();
        return this.finishNode(node, "TSTypeQuery");
      }
      tsParseMappedTypeParameter() {
        let node = this.startNode();
        return node.name = this.tsParseTypeParameterName(), node.constraint = this.tsExpectThenParseType(tt._in), this.finishNode(node, "TSTypeParameter");
      }
      tsParseMappedType() {
        let node = this.startNode();
        if (this.expect(tt.braceL), this.match(tt.plusMin))
          node.readonly = this.value, this.next(), this.expectContextual("readonly");
        else if (this.eatContextual("readonly"))
          node.readonly = !0;
        if (this.expect(tt.bracketL), node.typeParameter = this.tsParseMappedTypeParameter(), node.nameType = this.eatContextual("as") ? this.tsParseType() : null, this.expect(tt.bracketR), this.match(tt.plusMin))
          node.optional = this.value, this.next(), this.expect(tt.question);
        else if (this.eat(tt.question))
          node.optional = !0;
        return node.typeAnnotation = this.tsTryParseType(), this.semicolon(), this.expect(tt.braceR), this.finishNode(node, "TSMappedType");
      }
      tsParseTypeLiteral() {
        let node = this.startNode();
        return node.members = this.tsParseObjectTypeMembers(), this.finishNode(node, "TSTypeLiteral");
      }
      tsIsTupleElementLabel() {
        if (!tokenIsKeywordOrIdentifier(this.type))
          return !1;
        let nextToken = this.lookahead();
        if (nextToken.type === tt.colon)
          return !0;
        if (nextToken.type !== tt.question)
          return !1;
        return this.lookahead(2).type === tt.colon;
      }
      tsParseTupleElementType() {
        let startLoc = this.startLoc, startPos = this.start, rest = this.eat(tt.ellipsis), type;
        if (this.tsIsTupleElementLabel()) {
          let labeledNode = this.startNode();
          labeledNode.label = this.parseIdent(!0), labeledNode.optional = this.eat(tt.question), this.expect(tt.colon), labeledNode.elementType = this.tsParseType(), type = this.finishNode(labeledNode, "TSNamedTupleMember");
        } else {
          type = this.tsParseType();
          let optional = this.eat(tt.question);
          if (this.eat(tt.colon))
            this.raise(type.start, TypeScriptError.InvalidTupleMemberLabel);
          if (optional) {
            let optionalTypeNode = this.startNodeAtNode(type);
            optionalTypeNode.typeAnnotation = type, type = this.finishNode(optionalTypeNode, "TSOptionalType");
          }
        }
        if (rest) {
          let restNode = this.startNodeAt(startPos, startLoc);
          restNode.typeAnnotation = type, type = this.finishNode(restNode, "TSRestType");
        }
        return type;
      }
      tsParseTupleType() {
        let node = this.startNode();
        node.elementTypes = this.tsParseBracketedList("TupleElementTypes", this.tsParseTupleElementType.bind(this), !0, !1);
        let seenOptionalElement = !1;
        return node.elementTypes.forEach((elementNode) => {
          let { type } = elementNode;
          if (seenOptionalElement && type !== "TSRestType" && type !== "TSOptionalType" && !(type === "TSNamedTupleMember" && elementNode.optional))
            this.raise(elementNode.start, TypeScriptError.OptionalTypeBeforeRequired);
          if (seenOptionalElement ||= type === "TSNamedTupleMember" && elementNode.optional || type === "TSOptionalType", type === "TSRestType")
            elementNode = elementNode.typeAnnotation;
        }), this.finishNode(node, "TSTupleType");
      }
      tsParseTemplateLiteralType() {
        let node = this.startNode();
        return node.literal = this.parseTemplate({ isTagged: !1 }), this.finishNode(node, "TSLiteralType");
      }
      tsParseTypeReference() {
        let node = this.startNode();
        if (node.typeName = this.tsParseEntityName(), !this.hasPrecedingLineBreak() && this.tsMatchLeftRelational())
          node.typeArguments = this.tsParseTypeArguments();
        return this.finishNode(node, "TSTypeReference");
      }
      tsMatchLeftRelational() {
        return this.match(tt.relational) && this.value === "<";
      }
      tsMatchRightRelational() {
        return this.match(tt.relational) && this.value === ">";
      }
      tsParseParenthesizedType() {
        let node = this.startNode();
        return this.expect(tt.parenL), node.typeAnnotation = this.tsParseType(), this.expect(tt.parenR), this.finishNode(node, "TSParenthesizedType");
      }
      tsParseNonArrayType() {
        switch (this.type) {
          case tt.string:
          case tt.num:
          case tt._true:
          case tt._false:
            return this.tsParseLiteralTypeNode();
          case tt.plusMin:
            if (this.value === "-") {
              let node = this.startNode();
              if (this.lookahead().type !== tt.num)
                this.unexpected();
              return node.literal = this.parseMaybeUnary(), this.finishNode(node, "TSLiteralType");
            }
            break;
          case tt._this:
            return this.tsParseThisTypeOrThisTypePredicate();
          case tt._typeof:
            return this.tsParseTypeQuery();
          case tt._import:
            return this.tsParseImportType();
          case tt.braceL:
            return this.tsLookAhead(this.tsIsStartOfMappedType.bind(this)) ? this.tsParseMappedType() : this.tsParseTypeLiteral();
          case tt.bracketL:
            return this.tsParseTupleType();
          case tt.parenL:
            return this.tsParseParenthesizedType();
          case tt.backQuote:
          case tt.dollarBraceL:
            return this.tsParseTemplateLiteralType();
          default: {
            let { type } = this;
            if (tokenIsKeywordOrIdentifier(type) || type === tt._void || type === tt._null) {
              let nodeType = type === tt._void ? "TSVoidKeyword" : type === tt._null ? "TSNullKeyword" : keywordTypeFromName(this.value);
              if (nodeType !== void 0 && this.lookaheadCharCode() !== 46) {
                let node = this.startNode();
                return this.next(), this.finishNode(node, nodeType);
              }
              return this.tsParseTypeReference();
            }
          }
        }
        this.unexpected();
      }
      tsParseArrayTypeOrHigher() {
        let type = this.tsParseNonArrayType();
        while (!this.hasPrecedingLineBreak() && this.eat(tt.bracketL))
          if (this.match(tt.bracketR)) {
            let node = this.startNodeAtNode(type);
            node.elementType = type, this.expect(tt.bracketR), type = this.finishNode(node, "TSArrayType");
          } else {
            let node = this.startNodeAtNode(type);
            node.objectType = type, node.indexType = this.tsParseType(), this.expect(tt.bracketR), type = this.finishNode(node, "TSIndexedAccessType");
          }
        return type;
      }
      tsParseTypeOperatorOrHigher() {
        return tokenIsTSTypeOperator(this.type) && !this.containsEsc ? this.tsParseTypeOperator() : this.isContextual("infer") ? this.tsParseInferType() : this.tsInAllowConditionalTypesContext(() => this.tsParseArrayTypeOrHigher());
      }
      tsParseIntersectionTypeOrHigher() {
        return this.tsParseUnionOrIntersectionType("TSIntersectionType", this.tsParseTypeOperatorOrHigher.bind(this), tt.bitwiseAND);
      }
      tsParseUnionTypeOrHigher() {
        return this.tsParseUnionOrIntersectionType("TSUnionType", this.tsParseIntersectionTypeOrHigher.bind(this), tt.bitwiseOR);
      }
      tsParseNonConditionalType() {
        if (this.tsIsStartOfFunctionType())
          return this.tsParseFunctionOrConstructorType("TSFunctionType");
        if (this.match(tt._new))
          return this.tsParseFunctionOrConstructorType("TSConstructorType");
        else if (this.isAbstractConstructorSignature())
          return this.tsParseFunctionOrConstructorType("TSConstructorType", !0);
        return this.tsParseUnionTypeOrHigher();
      }
      tsParseType() {
        assert(this.inType);
        let type = this.tsParseNonConditionalType();
        if (this.inDisallowConditionalTypesContext || this.hasPrecedingLineBreak() || !this.eat(tt._extends))
          return type;
        let node = this.startNodeAtNode(type);
        return node.checkType = type, node.extendsType = this.tsInDisallowConditionalTypesContext(() => this.tsParseNonConditionalType()), this.expect(tt.question), node.trueType = this.tsInAllowConditionalTypesContext(() => this.tsParseType()), this.expect(tt.colon), node.falseType = this.tsInAllowConditionalTypesContext(() => this.tsParseType()), this.finishNode(node, "TSConditionalType");
      }
      tsIsUnambiguouslyIndexSignature() {
        if (this.next(), tokenIsIdentifier(this.type))
          return this.next(), this.match(tt.colon);
        return !1;
      }
      tsInType(cb) {
        let oldInType = this.inType;
        this.inType = !0;
        try {
          return cb();
        } finally {
          this.inType = oldInType;
        }
      }
      tsTryParseIndexSignature(node) {
        if (!(this.match(tt.bracketL) && this.tsLookAhead(this.tsIsUnambiguouslyIndexSignature.bind(this))))
          return;
        this.expect(tt.bracketL);
        let id = this.parseIdent();
        id.typeAnnotation = this.tsParseTypeAnnotation(), this.resetEndLocation(id), this.expect(tt.bracketR), node.parameters = [id];
        let type = this.tsTryParseTypeAnnotation();
        if (type)
          node.typeAnnotation = type;
        return this.tsParseTypeMemberSemicolon(), this.finishNode(node, "TSIndexSignature");
      }
      tsParseNoneModifiers(node) {
        this.tsParseModifiers({
          modified: node,
          allowedModifiers: [],
          disallowedModifiers: ["in", "out"],
          errorTemplate: TypeScriptError.InvalidModifierOnTypeParameterPositions
        });
      }
      tsParseTypeParameter(parseModifiers = this.tsParseNoneModifiers.bind(this)) {
        let node = this.startNode();
        return parseModifiers(node), node.name = this.tsParseTypeParameterName(), node.constraint = this.tsEatThenParseType(tt._extends), node.default = this.tsEatThenParseType(tt.eq), this.finishNode(node, "TSTypeParameter");
      }
      tsParseTypeParameters(parseModifiers) {
        let node = this.startNode();
        if (this.tsMatchLeftRelational() || this.matchJsx("jsxTagStart"))
          this.next();
        else
          this.unexpected();
        let refTrailingCommaPos = { value: -1 };
        if (node.params = this.tsParseBracketedList("TypeParametersOrArguments", this.tsParseTypeParameter.bind(this, parseModifiers), !1, !0, refTrailingCommaPos), node.params.length === 0)
          this.raise(this.start, TypeScriptError.EmptyTypeParameters);
        if (refTrailingCommaPos.value !== -1)
          this.addExtra(node, "trailingComma", refTrailingCommaPos.value);
        return this.finishNode(node, "TSTypeParameterDeclaration");
      }
      tsTryParseTypeParameters(parseModifiers) {
        if (this.tsMatchLeftRelational())
          return this.tsParseTypeParameters(parseModifiers);
      }
      tsTryParse(f) {
        let frame = this.beginParseEffectScope(), result;
        try {
          result = f();
        } catch (error) {
          throw this.parseEffects.rollback(frame), error;
        }
        if (result !== void 0 && result !== !1)
          return this.parseEffects.commit(frame), result;
        this.parseEffects.rollback(frame);
        return;
      }
      tsTokenCanFollowModifier() {
        return (this.match(tt.bracketL) || this.match(tt.braceL) || this.match(tt.star) || this.match(tt.ellipsis) || this.match(tt.privateId) || this.isLiteralPropertyName()) && !this.hasPrecedingLineBreak();
      }
      tsNextTokenCanFollowModifier() {
        return this.next(!0), this.tsTokenCanFollowModifier();
      }
      tsParseModifier(allowedModifiers, stopOnStartOfClassStaticBlock) {
        let modifier = this.value;
        if (allowedModifiers.indexOf(modifier) !== -1 && !this.containsEsc) {
          if (stopOnStartOfClassStaticBlock && this.tsIsStartOfStaticBlocks())
            return;
          if (this.tsTryParse(this.tsNextTokenCanFollowModifier.bind(this)))
            return modifier;
        }
        return;
      }
      tsParseModifiersByMap({
        modified,
        map
      }) {
        for (let key of Object.keys(map))
          modified[key] = map[key];
      }
      tsParseModifiers({
        modified,
        allowedModifiers,
        disallowedModifiers,
        stopOnStartOfClassStaticBlock,
        errorTemplate = TypeScriptError.InvalidModifierOnTypeMember
      }) {
        let modifiedMap = {}, enforceOrder = (loc, modifier, before, after) => {
          if (modifier === before && modified[after])
            this.raise(loc.column, TypeScriptError.InvalidModifiersOrder({ orderedModifiers: [before, after] }));
        }, incompatible = (loc, modifier, mod1, mod2) => {
          if (modified[mod1] && modifier === mod2 || modified[mod2] && modifier === mod1)
            this.raise(loc.column, TypeScriptError.IncompatibleModifiers({ modifiers: [mod1, mod2] }));
        };
        for (;; ) {
          let startLoc = this.startLoc, modifier = this.tsParseModifier(allowedModifiers.concat(disallowedModifiers ?? []), stopOnStartOfClassStaticBlock);
          if (!modifier)
            break;
          if (tsIsAccessModifier(modifier))
            if (modified.accessibility)
              this.raise(this.start, TypeScriptError.DuplicateAccessibilityModifier());
            else
              enforceOrder(startLoc, modifier, modifier, "override"), enforceOrder(startLoc, modifier, modifier, "static"), enforceOrder(startLoc, modifier, modifier, "readonly"), enforceOrder(startLoc, modifier, modifier, "accessor"), modifiedMap.accessibility = modifier, modified.accessibility = modifier;
          else if (tsIsVarianceAnnotations(modifier))
            if (modified[modifier])
              this.raise(this.start, TypeScriptError.DuplicateModifier({ modifier }));
            else
              enforceOrder(startLoc, modifier, "in", "out"), modifiedMap[modifier] = modifier, modified[modifier] = !0;
          else if (tsIsClassAccessor(modifier))
            if (modified[modifier])
              this.raise(this.start, TypeScriptError.DuplicateModifier({ modifier }));
            else
              incompatible(startLoc, modifier, "accessor", "readonly"), incompatible(startLoc, modifier, "accessor", "override"), modifiedMap[modifier] = modifier, modified[modifier] = !0;
          else if (modifier === "const")
            if (modified[modifier])
              this.raise(this.start, TypeScriptError.DuplicateModifier({ modifier }));
            else
              modifiedMap[modifier] = modifier, modified[modifier] = !0;
          else if (Object.hasOwnProperty.call(modified, modifier))
            this.raise(this.start, TypeScriptError.DuplicateModifier({ modifier }));
          else
            enforceOrder(startLoc, modifier, "static", "readonly"), enforceOrder(startLoc, modifier, "static", "override"), enforceOrder(startLoc, modifier, "override", "readonly"), enforceOrder(startLoc, modifier, "abstract", "override"), incompatible(startLoc, modifier, "declare", "override"), incompatible(startLoc, modifier, "static", "abstract"), modifiedMap[modifier] = modifier, modified[modifier] = !0;
          if (disallowedModifiers?.includes(modifier))
            this.raise(this.start, errorTemplate);
        }
        return modifiedMap;
      }
      tsParseInOutModifiers(node) {
        this.tsParseModifiers({
          modified: node,
          allowedModifiers: ["in", "out"],
          disallowedModifiers: [
            "public",
            "private",
            "protected",
            "readonly",
            "declare",
            "abstract",
            "override"
          ],
          errorTemplate: TypeScriptError.InvalidModifierOnTypeParameter
        });
      }
      tsParseClassTypeParameterModifiers(node) {
        this.tsParseModifiers({
          modified: node,
          allowedModifiers: ["const", "in", "out"],
          disallowedModifiers: [
            "public",
            "private",
            "protected",
            "readonly",
            "declare",
            "abstract",
            "override"
          ],
          errorTemplate: TypeScriptError.InvalidModifierOnTypeParameter
        });
      }
      parseMaybeUnary(refExpressionErrors, sawUnary, incDec, forInit) {
        if (!options?.jsx && this.tsMatchLeftRelational())
          return this.tsParseTypeAssertion();
        else
          return super.parseMaybeUnary(refExpressionErrors, sawUnary, incDec, forInit);
      }
      tsParseTypeAssertion() {
        if (disallowAmbiguousJSXLike)
          this.raise(this.start, TypeScriptError.ReservedTypeAssertion);
        let result = this.tryParse(() => {
          let node = this.startNode(), _const = this.tsTryNextParseConstantContext();
          return node.typeAnnotation = _const || this.tsNextThenParseType(), this.expect(tt.relational), node.expression = this.parseMaybeUnary(), this.finishNode(node, "TSTypeAssertion");
        });
        if (result.error)
          return this.tsParseTypeParameters(this.tsParseConstModifier);
        else
          return result.node;
      }
      tsParseTypeArguments(inExpression = !1) {
        let node = this.startNode();
        if (node.params = this.tsInType(() => this.tsInNoContext(() => (this.expect(tt.relational), this.tsParseDelimitedList("TypeParametersOrArguments", this.tsParseType.bind(this))))), node.params.length === 0)
          this.raise(this.start, TypeScriptError.EmptyTypeArguments);
        if (inExpression && this.curContext() !== tsTokContexts.tc_oTag)
          this.reScan_lt_gt();
        if (!this.tsMatchRightRelational())
          this.unexpected();
        return this.exprAllowed = !1, this.next(), this.finishNode(node, "TSTypeParameterInstantiation");
      }
      tsParseHeritageClause(token) {
        let originalStart = this.start, delimitedList = this.tsParseDelimitedList("HeritageClauseElement", () => {
          let node = this.startNode();
          if (node.expression = this.tsParseEntityName(), this.tsMatchLeftRelational())
            node.typeParameters = this.tsParseTypeArguments();
          return this.finishNode(node, "TSExpressionWithTypeArguments");
        });
        if (!delimitedList.length)
          this.raise(originalStart, TypeScriptError.EmptyHeritageClauseType({ token }));
        return delimitedList;
      }
      tsParseTypeMemberSemicolon() {
        if (!this.eat(tt.comma) && !this.isLineTerminator())
          this.expect(tt.semi);
      }
      tsTryParseAndCatch(f) {
        let result = this.tryParse((abort) => f() || abort());
        if (result.aborted || !result.node)
          return;
        return result.node;
      }
      tsParseSignatureMember(kind, node) {
        return this.tsFillSignature(tt.colon, node), this.tsParseTypeMemberSemicolon(), this.finishNode(node, kind);
      }
      tsParsePropertyOrMethodSignature(node, readonly) {
        if (this.eat(tt.question))
          node.optional = !0;
        let nodeAny = node;
        if (this.match(tt.parenL) || this.tsMatchLeftRelational()) {
          if (readonly)
            this.raise(node.start, TypeScriptError.ReadonlyForMethodSignature);
          let method = nodeAny;
          if (method.kind && this.tsMatchLeftRelational())
            this.raise(this.start, TypeScriptError.AccesorCannotHaveTypeParameters);
          this.tsFillSignature(tt.colon, method), this.tsParseTypeMemberSemicolon();
          let paramsKey = "parameters", returnTypeKey = "typeAnnotation";
          if (method.kind === "get") {
            if (method[paramsKey].length > 0) {
              if (this.raise(this.start, "A 'get' accesor must not have any formal parameters."), this.isThisParam(method[paramsKey][0]))
                this.raise(this.start, TypeScriptError.AccesorCannotDeclareThisParameter);
            }
          } else if (method.kind === "set") {
            if (method[paramsKey].length !== 1)
              this.raise(this.start, "A 'get' accesor must not have any formal parameters.");
            else {
              let firstParameter = method[paramsKey][0];
              if (this.isThisParam(firstParameter))
                this.raise(this.start, TypeScriptError.AccesorCannotDeclareThisParameter);
              if (firstParameter.type === "Identifier" && firstParameter.optional)
                this.raise(this.start, TypeScriptError.SetAccesorCannotHaveOptionalParameter);
              if (firstParameter.type === "RestElement")
                this.raise(this.start, TypeScriptError.SetAccesorCannotHaveRestParameter);
            }
            if (method[returnTypeKey])
              this.raise(method[returnTypeKey].start, TypeScriptError.SetAccesorCannotHaveReturnType);
          } else
            method.kind = "method";
          return this.finishNode(method, "TSMethodSignature");
        } else {
          let property = nodeAny;
          if (readonly)
            property.readonly = !0;
          let type = this.tsTryParseTypeAnnotation();
          if (type)
            property.typeAnnotation = type;
          return this.tsParseTypeMemberSemicolon(), this.finishNode(property, "TSPropertySignature");
        }
      }
      tsParseTypeMember() {
        let node = this.startNode();
        if (this.match(tt.parenL) || this.tsMatchLeftRelational())
          return this.tsParseSignatureMember("TSCallSignatureDeclaration", node);
        if (this.match(tt._new)) {
          let id = this.startNode();
          if (this.next(), this.match(tt.parenL) || this.tsMatchLeftRelational())
            return this.tsParseSignatureMember("TSConstructSignatureDeclaration", node);
          else
            return node.key = this.createIdentifier(id, "new"), this.tsParsePropertyOrMethodSignature(node, !1);
        }
        this.tsParseModifiers({
          modified: node,
          allowedModifiers: ["readonly"],
          disallowedModifiers: [
            "declare",
            "abstract",
            "private",
            "protected",
            "public",
            "static",
            "override"
          ]
        });
        let idx = this.tsTryParseIndexSignature(node);
        if (idx)
          return idx;
        if (this.parsePropertyName(node), !node.computed && node.key.type === "Identifier" && (node.key.name === "get" || node.key.name === "set") && this.tsTokenCanFollowModifier())
          node.kind = node.key.name, this.parsePropertyName(node);
        return this.tsParsePropertyOrMethodSignature(node, !!node.readonly);
      }
      tsParseList(kind, parseElement) {
        let result = [];
        while (!this.tsIsListTerminator(kind))
          result.push(parseElement());
        return result;
      }
      tsParseObjectTypeMembers() {
        this.expect(tt.braceL);
        let members = this.tsParseList("TypeMembers", this.tsParseTypeMember.bind(this));
        return this.expect(tt.braceR), members;
      }
      tsParseInterfaceDeclaration(node, properties = {}) {
        if (this.hasFollowingLineBreak())
          return null;
        if (this.expectContextual("interface"), properties.declare)
          node.declare = !0;
        if (tokenIsIdentifier(this.type)) {
          node.id = this.parseIdent(), this.checkLValSimple(node.id, acornScope.BIND_TS_INTERFACE);
          let scope = this.currentScope();
          this.maybeExportDefined(scope, node.id.name);
        } else
          node.id = null, this.raise(this.start, TypeScriptError.MissingInterfaceName);
        if (node.typeParameters = this.tsTryParseTypeParameters(this.tsParseInOutModifiers.bind(this)), this.eat(tt._extends))
          node.extends = this.tsParseHeritageClause("extends");
        let body = this.startNode();
        return body.body = this.tsParseInterfaceBody(), node.body = this.finishNode(body, "TSInterfaceBody"), this.finishNode(node, "TSInterfaceDeclaration");
      }
      tsParseInterfaceBody() {
        this.expect(tt.braceL);
        let oldInType = this.inType;
        this.inType = !0;
        let members = this.tsParseList("TypeMembers", this.tsParseTypeMember.bind(this));
        return this.inType = oldInType, this.expect(tt.braceR), members;
      }
      tsParseAbstractDeclaration(node) {
        if (this.match(tt._class))
          return node.abstract = !0, this.parseClass(node, !0);
        else if (this.ts_isContextual(tokTypes.interface)) {
          if (!this.hasFollowingLineBreak())
            return node.abstract = !0, this.tsParseInterfaceDeclaration(node);
        } else
          this.unexpected(node.start);
      }
      tsIsDeclarationStart() {
        return tokenIsTSDeclarationStart(this.type);
      }
      tsParseExpressionStatement(node, expr) {
        switch (expr.name) {
          case "declare": {
            let declaration = this.tsTryParseDeclare(node);
            if (declaration)
              return declaration.declare = !0, declaration;
            break;
          }
          case "global":
            if (this.match(tt.braceL)) {
              this.enterScope(TS_SCOPE_TS_MODULE);
              let mod = node;
              return mod.global = !0, mod.id = expr, mod.body = this.tsParseModuleBlock(), super.exitScope(), this.finishNode(mod, "TSModuleDeclaration");
            }
            break;
          default:
            return this.tsParseDeclaration(node, expr.name, !1);
        }
      }
      tsParseModuleReference() {
        return this.tsIsExternalModuleReference() ? this.tsParseExternalModuleReference() : this.tsParseEntityName(!1);
      }
      tsIsExportDefaultSpecifier() {
        let { type } = this, isAsync = this.isAsyncFunction(), isLet = this.isLet();
        if (tokenIsIdentifier(type)) {
          if (isAsync && !this.containsEsc || isLet)
            return !1;
          if ((type === tokTypes.type || type === tokTypes.interface) && !this.containsEsc) {
            let ahead = this.lookahead();
            if (tokenIsIdentifier(ahead.type) && !this.isContextualWithState("from", ahead) || ahead.type === tt.braceL)
              return !1;
          }
        } else if (!this.match(tt._default))
          return !1;
        let next = this.nextTokenStart(), hasFrom = this.isUnparsedContextual(next, "from");
        if (this.input.charCodeAt(next) === 44 || tokenIsIdentifier(this.type) && hasFrom)
          return !0;
        if (this.match(tt._default) && hasFrom) {
          let nextAfterFrom = this.input.charCodeAt(this.nextTokenStartSince(next + 4));
          return nextAfterFrom === 34 || nextAfterFrom === 39;
        }
        return !1;
      }
      tsInAmbientContext(cb) {
        let oldIsAmbientContext = this.isAmbientContext;
        this.isAmbientContext = !0;
        try {
          return cb();
        } finally {
          this.isAmbientContext = oldIsAmbientContext;
        }
      }
      tsCheckLineTerminator(next) {
        if (next) {
          if (this.hasFollowingLineBreak())
            return !1;
          return this.next(), !0;
        }
        return !this.isLineTerminator();
      }
      tsParseModuleOrNamespaceDeclaration(node, nested = !1) {
        if (node.id = this.parseIdent(), !nested)
          this.checkLValSimple(node.id, acornScope.BIND_TS_NAMESPACE);
        if (this.eat(tt.dot)) {
          let inner = this.startNode();
          this.tsParseModuleOrNamespaceDeclaration(inner, !0), node.body = inner;
        } else
          this.enterScope(TS_SCOPE_TS_MODULE), node.body = this.tsParseModuleBlock(), super.exitScope();
        return this.finishNode(node, "TSModuleDeclaration");
      }
      checkLValSimple(expr, bindingType = acornScope.BIND_NONE, checkClashes) {
        while (expr.type === "TSNonNullExpression" || expr.type === "TSAsExpression" || expr.type === "TSSatisfiesExpression" || expr.type === "TSTypeAssertion")
          expr = expr.expression;
        return super.checkLValSimple(expr, bindingType, checkClashes);
      }
      isSimpleAssignTarget(expr) {
        while (expr.type === "TSNonNullExpression" || expr.type === "TSAsExpression" || expr.type === "TSSatisfiesExpression" || expr.type === "TSTypeAssertion")
          expr = expr.expression;
        return super.isSimpleAssignTarget(expr);
      }
      tsParseTypeAliasDeclaration(node) {
        node.id = this.parseIdent(), this.checkLValSimple(node.id, acornScope.BIND_TS_TYPE);
        let scope = this.currentScope();
        return this.maybeExportDefined(scope, node.id.name), node.typeAnnotation = this.tsInType(() => {
          if (node.typeParameters = this.tsTryParseTypeParameters(this.tsParseInOutModifiers.bind(this)), this.expect(tt.eq), this.ts_isContextual(tokTypes.interface) && this.lookahead().type !== tt.dot) {
            let node2 = this.startNode();
            return this.next(), this.finishNode(node2, "TSIntrinsicKeyword");
          }
          return this.tsParseType();
        }), this.semicolon(), this.finishNode(node, "TSTypeAliasDeclaration");
      }
      tsParseDeclaration(node, value, next) {
        switch (value) {
          case "abstract":
            if (this.tsCheckLineTerminator(next) && (this.match(tt._class) || tokenIsIdentifier(this.type)))
              return this.tsParseAbstractDeclaration(node);
            break;
          case "module":
            if (this.tsCheckLineTerminator(next)) {
              if (this.match(tt.string))
                return this.tsParseAmbientExternalModuleDeclaration(node);
              else if (tokenIsIdentifier(this.type))
                return this.tsParseModuleOrNamespaceDeclaration(node);
            }
            break;
          case "namespace":
            if (this.tsCheckLineTerminator(next) && tokenIsIdentifier(this.type))
              return this.tsParseModuleOrNamespaceDeclaration(node);
            break;
          case "type":
            if (this.tsCheckLineTerminator(next) && tokenIsIdentifier(this.type))
              return this.tsParseTypeAliasDeclaration(node);
            break;
        }
      }
      tsTryParseExportDeclaration() {
        return this.tsParseDeclaration(this.startNode(), this.value, !0);
      }
      tsParseImportEqualsDeclaration(node, isExport) {
        node.isExport = isExport || !1, node.id = this.parseIdent(), this.checkLValSimple(node.id, acornScope.BIND_LEXICAL), super.expect(tt.eq);
        let moduleReference = this.tsParseModuleReference();
        if (node.importKind === "type" && moduleReference.type !== "TSExternalModuleReference")
          this.raise(moduleReference.start, TypeScriptError.ImportAliasHasImportType);
        return node.moduleReference = moduleReference, super.semicolon(), this.finishNode(node, "TSImportEqualsDeclaration");
      }
      isExportDefaultSpecifier() {
        if (this.tsIsDeclarationStart())
          return !1;
        let { type } = this;
        if (tokenIsIdentifier(type)) {
          if (this.isContextual("async") || this.isContextual("let"))
            return !1;
          if ((type === tokTypes.type || type === tokTypes.interface) && !this.containsEsc) {
            let ahead = this.lookahead();
            if (tokenIsIdentifier(ahead.type) && !this.isContextualWithState("from", ahead) || ahead.type === tt.braceL)
              return !1;
          }
        } else if (!this.match(tt._default))
          return !1;
        let next = this.nextTokenStart(), hasFrom = this.isUnparsedContextual(next, "from");
        if (this.input.charCodeAt(next) === 44 || tokenIsIdentifier(this.type) && hasFrom)
          return !0;
        if (this.match(tt._default) && hasFrom) {
          let nextAfterFrom = this.input.charCodeAt(this.nextTokenStartSince(next + 4));
          return nextAfterFrom === 34 || nextAfterFrom === 39;
        }
        return !1;
      }
      parseTemplate({ isTagged = !1 } = {}) {
        let node = this.startNode();
        this.next(), node.expressions = [];
        let curElt = this.parseTemplateElement({ isTagged });
        node.quasis = [curElt];
        while (!curElt.tail) {
          if (this.type === tt.eof)
            this.raise(this.pos, "Unterminated template literal");
          this.expect(tt.dollarBraceL), node.expressions.push(this.inType ? this.tsParseType() : this.parseExpression()), this.expect(tt.braceR), node.quasis.push(curElt = this.parseTemplateElement({ isTagged }));
        }
        return this.next(), this.finishNode(node, "TemplateLiteral");
      }
      parseFunction(node, statement, allowExpressionBody, isAsync, forInit) {
        if (this.initFunction(node), this.ecmaVersion >= 9 || this.ecmaVersion >= 6 && !isAsync) {
          if (this.type === tt.star && statement & FUNC_HANGING_STATEMENT2)
            this.unexpected();
          node.generator = this.eat(tt.star);
        }
        if (this.ecmaVersion >= 8)
          node.async = !!isAsync;
        if (statement & FUNC_STATEMENT2)
          node.id = statement & FUNC_NULLABLE_ID2 && this.type !== tt.name ? null : this.parseIdent();
        let oldYieldPos = this.yieldPos, oldAwaitPos = this.awaitPos, oldAwaitIdentPos = this.awaitIdentPos, oldMaybeInArrowParameters = this.maybeInArrowParameters;
        if (this.maybeInArrowParameters = !1, this.yieldPos = 0, this.awaitPos = 0, this.awaitIdentPos = 0, this.enterScope(functionFlags2(node.async, node.generator)), !(statement & FUNC_STATEMENT2))
          node.id = this.type === tt.name ? this.parseIdent() : null;
        this.parseFunctionParams(node);
        let isDeclaration = statement & FUNC_STATEMENT2;
        if (this.parseFunctionBody(node, allowExpressionBody, !1, forInit, {
          isFunctionDeclaration: isDeclaration
        }), isDeclaration && this.isAmbientContext && node.id) {
          if (this.currentScope().flags & acornScope.SCOPE_TOP)
            this.declareName(node.id.name, acornScope.BIND_FLAGS_TS_EXPORT_ONLY, node.id.start);
        }
        if (this.yieldPos = oldYieldPos, this.awaitPos = oldAwaitPos, this.awaitIdentPos = oldAwaitIdentPos, statement & FUNC_STATEMENT2 && node.id && !(statement & FUNC_HANGING_STATEMENT2))
          if (node.body)
            this.checkLValSimple(node.id, this.strict || node.generator || node.async ? this.treatFunctionsAsVar ? acornScope.BIND_VAR : acornScope.BIND_LEXICAL : acornScope.BIND_FUNCTION);
          else
            this.checkLValSimple(node.id, acornScope.BIND_NONE);
        return this.maybeInArrowParameters = oldMaybeInArrowParameters, this.finishNode(node, isDeclaration ? "FunctionDeclaration" : "FunctionExpression");
      }
      parseFunctionBody(node, isArrowFunction = !1, isMethod = !1, forInit = !1, tsConfig) {
        if (this.match(tt.colon))
          node.returnType = this.tsParseTypeOrTypePredicateAnnotation(tt.colon);
        let bodilessType = tsConfig?.isFunctionDeclaration ? "TSDeclareFunction" : tsConfig?.isClassMethod ? "TSDeclareMethod" : void 0;
        if (bodilessType && !this.match(tt.braceL) && this.isLineTerminator())
          return this.exitScope(), this.finishNode(node, bodilessType);
        if (bodilessType === "TSDeclareFunction" && this.isAmbientContext) {
          if (this.raise(node.start, TypeScriptError.DeclareFunctionHasImplementation), node.declare)
            return super.parseFunctionBody(node, isArrowFunction, isMethod, !1), this.finishNode(node, bodilessType);
        }
        return super.parseFunctionBody(node, isArrowFunction, isMethod, forInit), node;
      }
      parseNew() {
        if (this.containsEsc)
          this.raiseRecoverable(this.start, "Escape sequence in keyword new");
        let node = this.startNode(), meta = this.parseIdent(!0);
        if (this.ecmaVersion >= 6 && this.eat(tt.dot)) {
          node.meta = meta;
          let containsEsc = this.containsEsc;
          if (node.property = this.parseIdent(!0), node.property.name !== "target")
            this.raiseRecoverable(node.property.start, "The only valid meta property for new is 'new.target'");
          if (containsEsc)
            this.raiseRecoverable(node.start, "'new.target' must not contain escaped characters");
          if (!this.allowNewDotTarget)
            this.raiseRecoverable(node.start, "'new.target' can only be used in functions and class static block");
          return this.finishNode(node, "MetaProperty");
        }
        let startPos = this.start, startLoc = this.startLoc, isImport = this.type === tt._import;
        if (node.callee = this.parseSubscripts(this.parseExprAtom(), startPos, startLoc, !0, !1), isImport && node.callee.type === "ImportExpression")
          this.raise(startPos, "Cannot use new with import()");
        let { callee } = node;
        if (callee.type === "TSInstantiationExpression" && !callee.extra?.parenthesized)
          node.typeArguments = callee.typeArguments, node.callee = callee.expression;
        if (this.eat(tt.parenL))
          node.arguments = this.parseExprList(tt.parenR, this.ecmaVersion >= 8, !1);
        else
          node.arguments = [];
        return this.finishNode(node, "NewExpression");
      }
      parseExprOp(left, leftStartPos, leftStartLoc, minPrec, forInit) {
        if (tt._in.binop > minPrec && !this.hasPrecedingLineBreak()) {
          let nodeType;
          if (this.isContextual("as"))
            nodeType = "TSAsExpression";
          if (this.isContextual("satisfies"))
            nodeType = "TSSatisfiesExpression";
          if (nodeType) {
            let node = this.startNodeAt(leftStartPos, leftStartLoc);
            node.expression = left;
            let _const = this.tsTryNextParseConstantContext();
            if (_const)
              node.typeAnnotation = _const;
            else
              node.typeAnnotation = this.tsNextThenParseType();
            return this.finishNode(node, nodeType), this.reScan_lt_gt(), this.parseExprOp(node, leftStartPos, leftStartLoc, minPrec, forInit);
          }
        }
        return super.parseExprOp(left, leftStartPos, leftStartLoc, minPrec, forInit);
      }
      parseImportSpecifiers() {
        let nodes = [], first = !0;
        if (acornTypeScript.tokenIsIdentifier(this.type)) {
          if (nodes.push(this.parseImportDefaultSpecifier()), !this.eat(tt.comma))
            return nodes;
        }
        if (this.type === tt.star)
          return nodes.push(this.parseImportNamespaceSpecifier()), nodes;
        this.expect(tt.braceL);
        while (!this.eat(tt.braceR)) {
          if (!first) {
            if (this.expect(tt.comma), this.afterTrailingComma(tt.braceR))
              break;
          } else
            first = !1;
          nodes.push(this.parseImportSpecifier());
        }
        return nodes;
      }
      parseImport(node) {
        let enterHead = this.lookahead();
        if (node.importKind = "value", this.importOrExportOuterKind = "value", tokenIsIdentifier(enterHead.type) || this.match(tt.star) || this.match(tt.braceL)) {
          let ahead = this.lookahead(2);
          if (ahead.type !== tt.comma && !this.isContextualWithState("from", ahead) && ahead.type !== tt.eq && this.ts_eatContextualWithState("type", 1, enterHead))
            this.importOrExportOuterKind = "type", node.importKind = "type", enterHead = this.lookahead(), ahead = this.lookahead(2);
          if (tokenIsIdentifier(enterHead.type) && ahead.type === tt.eq) {
            this.next();
            let importNode = this.tsParseImportEqualsDeclaration(node);
            return this.importOrExportOuterKind = "value", importNode;
          }
        }
        if (this.next(), this.type === tt.string)
          node.specifiers = [], node.source = this.parseExprAtom();
        else
          node.specifiers = this.parseImportSpecifiers(), this.expectContextual("from"), node.source = this.type === tt.string ? this.parseExprAtom() : this.unexpected();
        if (this.parseMaybeImportAttributes(node), this.semicolon(), this.finishNode(node, "ImportDeclaration"), this.importOrExportOuterKind = "value", node.importKind === "type" && node.specifiers.length > 1 && node.specifiers[0].type === "ImportDefaultSpecifier")
          this.raise(node.start, TypeScriptError.TypeImportCannotSpecifyDefaultAndNamed);
        return node;
      }
      parseExportDefaultDeclaration() {
        if (this.isAbstractClass()) {
          let cls = this.startNode();
          return this.next(), cls.abstract = !0, this.parseClass(cls, !0);
        }
        if (this.match(tokTypes.interface)) {
          let result = this.tsParseInterfaceDeclaration(this.startNode());
          if (result)
            return result;
        }
        return super.parseExportDefaultDeclaration();
      }
      parseExportAllDeclaration(node, exports) {
        if (this.ecmaVersion >= 11)
          if (this.eatContextual("as"))
            node.exported = this.parseModuleExportName(), this.checkExport(exports, node.exported, this.lastTokStart);
          else
            node.exported = null;
        if (this.expectContextual("from"), this.type !== tt.string)
          this.unexpected();
        return node.source = this.parseExprAtom(), this.parseMaybeImportAttributes(node), this.semicolon(), this.finishNode(node, "ExportAllDeclaration");
      }
      parseDynamicImport(node) {
        if (this.next(), node.source = this.parseMaybeAssign(), this.eat(tt.comma)) {
          let expr = this.parseExpression();
          node.arguments = [expr];
        }
        if (!this.eat(tt.parenR)) {
          let errorPos = this.start;
          if (this.eat(tt.comma) && this.eat(tt.parenR))
            this.raiseRecoverable(errorPos, "Trailing comma is not allowed in import()");
          else
            this.unexpected(errorPos);
        }
        return this.finishNode(node, "ImportExpression");
      }
      parseExport(node, exports) {
        let enterHead = this.lookahead();
        if (this.ts_eatWithState(tt._import, 2, enterHead)) {
          if (this.ts_isContextual(tokTypes.type) && this.lookaheadCharCode() !== 61)
            node.importKind = "type", this.importOrExportOuterKind = "type", this.next();
          else
            node.importKind = "value", this.importOrExportOuterKind = "value";
          let exportEqualsNode = this.tsParseImportEqualsDeclaration(node, !0);
          return this.importOrExportOuterKind = void 0, exportEqualsNode;
        } else if (this.ts_eatWithState(tt.eq, 2, enterHead)) {
          let assign = node;
          return assign.expression = this.parseExpression(), this.semicolon(), this.importOrExportOuterKind = void 0, this.finishNode(assign, "TSExportAssignment");
        } else if (this.ts_eatContextualWithState("as", 2, enterHead)) {
          let decl = node;
          return this.expectContextual("namespace"), decl.id = this.parseIdent(), this.semicolon(), this.importOrExportOuterKind = void 0, this.finishNode(decl, "TSNamespaceExportDeclaration");
        } else {
          let lookahead2 = this.lookahead(2).type;
          if (this.ts_isContextualWithState(enterHead, tokTypes.type) && (lookahead2 === tt.braceL || lookahead2 === tt.star))
            this.next(), this.importOrExportOuterKind = "type", node.exportKind = "type";
          else
            this.importOrExportOuterKind = "value", node.exportKind = "value";
          if (this.next(), this.eat(tt.star))
            return this.parseExportAllDeclaration(node, exports);
          if (this.eat(tt._default))
            return this.checkExport(exports, "default", this.lastTokStart), node.declaration = this.parseExportDefaultDeclaration(), this.finishNode(node, "ExportDefaultDeclaration");
          if (this.shouldParseExportStatement()) {
            if (node.declaration = this.parseExportDeclaration(node), node.declaration.type === "VariableDeclaration")
              this.checkVariableExport(exports, node.declaration.declarations);
            else
              this.checkExport(exports, node.declaration.id, node.declaration.id.start);
            node.specifiers = [], node.source = null;
          } else {
            if (node.declaration = null, node.specifiers = this.parseExportSpecifiers(exports), this.eatContextual("from")) {
              if (this.type !== tt.string)
                this.unexpected();
              node.source = this.parseExprAtom(), this.parseMaybeImportAttributes(node);
            } else {
              for (let spec of node.specifiers)
                if (this.checkUnreserved(spec.local), this.checkLocalExport(spec.local), spec.local.type === "Literal")
                  this.raise(spec.local.start, "A string literal cannot be used as an exported binding without `from`.");
              node.source = null;
            }
            this.semicolon();
          }
          return this.finishNode(node, "ExportNamedDeclaration");
        }
      }
      checkExport(exports, name, _) {
        if (!exports)
          return;
        if (typeof name !== "string")
          name = name.type === "Identifier" ? name.name : name.value;
        exports[name] = !0;
      }
      parseMaybeDefault(startPos, startLoc, left) {
        let node = super.parseMaybeDefault(startPos, startLoc, left);
        if (node.type === "AssignmentPattern" && node.typeAnnotation && node.right.start < node.typeAnnotation.start)
          this.raise(node.typeAnnotation.start, TypeScriptError.TypeAnnotationAfterAssign);
        return node;
      }
      typeCastToParameter(node) {
        return node.expression.typeAnnotation = node.typeAnnotation, this.resetEndLocation(node.expression, node.typeAnnotation.end, node.typeAnnotation.loc?.end), node.expression;
      }
      toAssignableList(exprList, isBinding) {
        if (!exprList)
          exprList = [];
        for (let i = 0;i < exprList.length; i++) {
          let expr = exprList[i];
          if (expr?.type === "TSTypeCastExpression")
            exprList[i] = this.typeCastToParameter(expr);
        }
        return super.toAssignableList(exprList, isBinding);
      }
      reportReservedArrowTypeParam(node) {
        if (node.params.length === 1 && !node.extra?.trailingComma && disallowAmbiguousJSXLike)
          this.raise(node.start, TypeScriptError.ReservedArrowTypeParam);
      }
      parseExprAtom(refDestructuringErrors, forInit, forNew) {
        if (this.type === tokTypes.jsxText)
          return this.jsx_parseText();
        else if (this.type === tokTypes.jsxTagStart)
          return this.jsx_parseElement();
        else if (this.type === tokTypes.at)
          return this.parseDecorators(), this.parseExprAtom();
        else if (tokenIsIdentifier(this.type)) {
          let canBeArrow = this.potentialArrowAt === this.start, startPos = this.start, startLoc = this.startLoc, containsEsc = this.containsEsc, id = this.parseIdent(!1);
          if (this.ecmaVersion >= 8 && !containsEsc && id.name === "async" && !this.canInsertSemicolon() && this.eat(tt._function))
            return this.overrideContext(tokContexts.f_expr), this.parseFunction(this.startNodeAt(startPos, startLoc), 0, !1, !0, forInit);
          if (canBeArrow && !this.canInsertSemicolon()) {
            if (this.eat(tt.arrow))
              return this.parseArrowExpression(this.startNodeAt(startPos, startLoc), [id], !1, forInit);
            if (this.ecmaVersion >= 8 && id.name === "async" && this.type === tt.name && !containsEsc && (!this.potentialArrowInForAwait || this.value !== "of" || this.containsEsc)) {
              if (id = this.parseIdent(!1), this.canInsertSemicolon() || !this.eat(tt.arrow))
                this.unexpected();
              return this.parseArrowExpression(this.startNodeAt(startPos, startLoc), [id], !0, forInit);
            }
          }
          return id;
        } else
          return super.parseExprAtom(refDestructuringErrors, forInit, forNew);
      }
      parseExprAtomDefault() {
        if (tokenIsIdentifier(this.type)) {
          let canBeArrow = this.potentialArrowAt === this.start, containsEsc = this.containsEsc, id = this.parseIdent();
          if (!containsEsc && id.name === "async" && !this.canInsertSemicolon()) {
            let { type } = this;
            if (type === tt._function)
              return this.next(), this.parseFunction(this.startNodeAtNode(id), void 0, !0, !0);
            else if (tokenIsIdentifier(type))
              if (this.lookaheadCharCode() === 61) {
                let paramId = this.parseIdent(!1);
                if (this.canInsertSemicolon() || !this.eat(tt.arrow))
                  this.unexpected();
                return this.parseArrowExpression(this.startNodeAtNode(id), [paramId], !0);
              } else
                return id;
          }
          if (canBeArrow && this.match(tt.arrow) && !this.canInsertSemicolon())
            return this.next(), this.parseArrowExpression(this.startNodeAtNode(id), [id], !1);
          return id;
        } else
          this.unexpected();
      }
      parseIdentNode() {
        let node = this.startNode();
        if (tokenIsKeywordOrIdentifier(this.type) && !((this.type.keyword === "class" || this.type.keyword === "function") && (this.lastTokEnd !== this.lastTokStart + 1 || this.input.charCodeAt(this.lastTokStart) !== 46)))
          node.name = this.value;
        else
          return super.parseIdentNode();
        return node;
      }
      parseVarStatement(node, kind, allowMissingInitializer = !1) {
        let { isAmbientContext } = this;
        this.next(), super.parseVar(node, !1, kind, allowMissingInitializer || isAmbientContext), this.semicolon();
        let declaration = this.finishNode(node, "VariableDeclaration");
        if (!isAmbientContext)
          return declaration;
        for (let { id, init } of declaration.declarations) {
          if (!init)
            continue;
          if (kind !== "const" || !!id.typeAnnotation)
            this.raise(init.start, TypeScriptError.InitializerNotAllowedInAmbientContext);
          else if (init.type !== "Literal" && (init.type !== "TemplateLiteral" || init.expressions.length > 0) && !isAmbientNumericUnaryExpression(init) && !isPossiblyLiteralEnum(init))
            this.raise(init.start, TypeScriptError.ConstInitiailizerMustBeStringOrNumericLiteralOrLiteralEnumReference);
        }
        return declaration;
      }
      parseStatement(context, topLevel, exports) {
        if (this.match(tokTypes.at))
          this.parseDecorators(!0);
        if (this.match(tt._const) && this.isLookaheadContextual("enum")) {
          let node = this.startNode();
          return this.expect(tt._const), this.tsParseEnumDeclaration(node, { const: !0 });
        }
        if (this.ts_isContextual(tokTypes.enum))
          return this.tsParseEnumDeclaration(this.startNode());
        if (this.ts_isContextual(tokTypes.interface)) {
          let result = this.tsParseInterfaceDeclaration(this.startNode());
          if (result)
            return result;
        }
        return super.parseStatement(context, topLevel, exports);
      }
      parseAccessModifier() {
        return this.tsParseModifier(["public", "protected", "private"]);
      }
      parsePostMemberNameModifiers(methodOrProp) {
        if (this.eat(tt.question))
          methodOrProp.optional = !0;
        if (methodOrProp.readonly && this.match(tt.parenL))
          this.raise(methodOrProp.start, TypeScriptError.ClassMethodHasReadonly);
        if (methodOrProp.declare && this.match(tt.parenL))
          this.raise(methodOrProp.start, TypeScriptError.ClassMethodHasDeclare);
      }
      parseExpressionStatement(node, expr) {
        return (expr.type === "Identifier" ? this.tsParseExpressionStatement(node, expr) : void 0) || super.parseExpressionStatement(node, expr);
      }
      shouldParseExportStatement() {
        if (this.tsIsDeclarationStart())
          return !0;
        if (this.match(tokTypes.at))
          return !0;
        return super.shouldParseExportStatement();
      }
      parseConditional(expr, startPos, startLoc, forInit, refDestructuringErrors) {
        if (this.eat(tt.question)) {
          let node = this.startNodeAt(startPos, startLoc);
          return node.test = expr, node.consequent = this.parseMaybeAssign(), this.expect(tt.colon), node.alternate = this.parseMaybeAssign(forInit), this.finishNode(node, "ConditionalExpression");
        }
        return expr;
      }
      parseMaybeConditional(forInit, refDestructuringErrors) {
        let startPos = this.start, startLoc = this.startLoc, expr = this.parseExprOps(forInit, refDestructuringErrors);
        if (this.checkExpressionErrors(refDestructuringErrors))
          return expr;
        if (!this.maybeInArrowParameters || !this.match(tt.question))
          return this.parseConditional(expr, startPos, startLoc, forInit, refDestructuringErrors);
        let result = this.tryParse(() => this.parseConditional(expr, startPos, startLoc, forInit, refDestructuringErrors));
        if (!result.node) {
          if (result.error)
            this.setOptionalParametersError(refDestructuringErrors, result.error);
          return expr;
        }
        return result.node;
      }
      parseParenItem(node) {
        let startPos = this.start, startLoc = this.startLoc;
        if (node = super.parseParenItem(node), this.eat(tt.question))
          node.optional = !0, this.resetEndLocation(node);
        if (this.match(tt.colon)) {
          let typeCastNode = this.startNodeAt(startPos, startLoc);
          return typeCastNode.expression = node, typeCastNode.typeAnnotation = this.tsParseTypeAnnotation(), this.finishNode(typeCastNode, "TSTypeCastExpression");
        }
        return node;
      }
      parseExportDeclaration(node) {
        if (!this.isAmbientContext && this.ts_isContextual(tokTypes.declare))
          return this.tsInAmbientContext(() => this.parseExportDeclaration(node));
        let startPos = this.start, startLoc = this.startLoc, isDeclare = this.eatContextual("declare");
        if (isDeclare && (this.ts_isContextual(tokTypes.declare) || !this.shouldParseExportStatement()))
          this.raise(this.start, TypeScriptError.ExpectedAmbientAfterExportDeclare);
        let declaration = tokenIsIdentifier(this.type) && this.tsTryParseExportDeclaration() || this.parseStatement(null);
        if (!declaration)
          return null;
        if (declaration.type === "TSInterfaceDeclaration" || declaration.type === "TSTypeAliasDeclaration" || isDeclare)
          node.exportKind = "type";
        if (isDeclare)
          this.resetStartLocation(declaration, startPos, startLoc), declaration.declare = !0;
        return declaration;
      }
      parseClassId(node, isStatement) {
        if (!isStatement && this.isContextual("implements"))
          return;
        super.parseClassId(node, isStatement);
        let typeParameters = this.tsTryParseTypeParameters(this.tsParseClassTypeParameterModifiers.bind(this));
        if (typeParameters)
          node.typeParameters = typeParameters;
      }
      parseClassPropertyAnnotation(node) {
        if (!node.optional) {
          if (this.value === "!" && this.eat(tt.prefix))
            node.definite = !0;
          else if (this.eat(tt.question))
            node.optional = !0;
        }
        let type = this.tsTryParseTypeAnnotation();
        if (type)
          node.typeAnnotation = type;
      }
      parseClassField(field) {
        if (field.key.type === "PrivateIdentifier") {
          if (field.abstract)
            this.raise(field.start, TypeScriptError.PrivateElementHasAbstract);
          if (field.accessibility)
            this.raise(field.start, TypeScriptError.PrivateElementHasAccessibility({
              modifier: field.accessibility
            }));
          this.parseClassPropertyAnnotation(field);
        } else {
          if (this.parseClassPropertyAnnotation(field), this.isAmbientContext && !(field.readonly && !field.typeAnnotation) && this.match(tt.eq))
            this.raise(this.start, TypeScriptError.DeclareClassFieldHasInitializer);
          if (field.abstract && this.match(tt.eq)) {
            let { key } = field;
            this.raise(this.start, TypeScriptError.AbstractPropertyHasInitializer({
              propertyName: key.type === "Identifier" && !field.computed ? key.name : `[${this.input.slice(key.start, key.end)}]`
            }));
          }
        }
        return super.parseClassField(field);
      }
      parseClassMethod(method, isGenerator, isAsync, allowsDirectSuper) {
        let isConstructor = method.kind === "constructor", isPrivate = method.key.type === "PrivateIdentifier", typeParameters = this.tsTryParseTypeParameters(this.tsParseConstModifier);
        if (isPrivate) {
          if (typeParameters)
            method.typeParameters = typeParameters;
          if (method.accessibility)
            this.raise(method.start, TypeScriptError.PrivateMethodsHasAccessibility({
              modifier: method.accessibility
            }));
        } else if (typeParameters && isConstructor)
          this.raise(typeParameters.start, TypeScriptError.ConstructorHasTypeParameters);
        let { declare = !1, kind } = method;
        if (declare && (kind === "get" || kind === "set"))
          this.raise(method.start, TypeScriptError.DeclareAccessor({ kind }));
        if (typeParameters)
          method.typeParameters = typeParameters;
        let key = method.key;
        if (method.kind === "constructor") {
          if (isGenerator)
            this.raise(key.start, "Constructor can't be a generator");
          if (isAsync)
            this.raise(key.start, "Constructor can't be an async method");
        } else if (method.static && checkKeyName2(method, "prototype"))
          this.raise(key.start, "Classes may not have a static property named prototype");
        let value = method.value = this.parseMethod(isGenerator, isAsync, allowsDirectSuper, !0, method);
        if (method.kind === "get" && value.params.length !== 0)
          this.raiseRecoverable(value.start, "getter should have no params");
        if (method.kind === "set" && value.params.length !== 1)
          this.raiseRecoverable(value.start, "setter should have exactly one param");
        if (method.kind === "set" && value.params[0].type === "RestElement")
          this.raiseRecoverable(value.params[0].start, "Setter cannot use rest params");
        return this.finishNode(method, "MethodDefinition");
      }
      isClassMethod() {
        return this.match(tt.relational);
      }
      parseClassElement(constructorAllowsSuper) {
        if (this.eat(tt.semi))
          return null;
        let node = this.startNode(), keyName = "", isGenerator = !1, isAsync = !1, kind = "method", isStatic = !1, modifiers = [
          "declare",
          "private",
          "public",
          "protected",
          "accessor",
          "override",
          "abstract",
          "readonly",
          "static"
        ], modifierMap = this.tsParseModifiers({
          modified: node,
          allowedModifiers: modifiers,
          disallowedModifiers: ["in", "out"],
          stopOnStartOfClassStaticBlock: !0,
          errorTemplate: TypeScriptError.InvalidModifierOnTypeParameterPositions
        });
        isStatic = Boolean(modifierMap.static);
        let callParseClassMemberWithIsStatic = () => {
          if (this.tsIsStartOfStaticBlocks()) {
            if (this.next(), this.next(), this.tsHasSomeModifiers(node, modifiers))
              this.raise(this.start, TypeScriptError.StaticBlockCannotHaveModifier);
            if (this.ecmaVersion >= 13)
              return super.parseClassStaticBlock(node), node;
          } else {
            let idx = this.tsTryParseIndexSignature(node);
            if (idx) {
              if (node.abstract)
                this.raise(node.start, TypeScriptError.IndexSignatureHasAbstract);
              if (node.accessibility)
                this.raise(node.start, TypeScriptError.IndexSignatureHasAccessibility({
                  modifier: node.accessibility
                }));
              if (node.declare)
                this.raise(node.start, TypeScriptError.IndexSignatureHasDeclare);
              if (node.override)
                this.raise(node.start, TypeScriptError.IndexSignatureHasOverride);
              return idx;
            }
            if (!this.inAbstractClass && node.abstract)
              this.raise(node.start, TypeScriptError.NonAbstractClassHasAbstractMethod);
            if (node.override) {
              if (!constructorAllowsSuper)
                this.raise(node.start, TypeScriptError.OverrideNotInSubClass);
            }
            if (node.static = isStatic, isStatic) {
              if (!(this.isClassElementNameStart() || this.type === tt.star))
                keyName = "static";
            }
            if (!keyName && this.ecmaVersion >= 8 && this.eatContextual("async"))
              if ((this.isClassElementNameStart() || this.type === tt.star) && !this.canInsertSemicolon())
                isAsync = !0;
              else
                keyName = "async";
            if (!keyName && (this.ecmaVersion >= 9 || !isAsync) && this.eat(tt.star))
              isGenerator = !0;
            if (!keyName && !isAsync && !isGenerator) {
              let lastValue = this.value;
              if (this.eatContextual("get") || this.eatContextual("set"))
                if (this.isClassElementNameStart())
                  kind = lastValue;
                else
                  keyName = lastValue;
            }
            if (keyName)
              node.computed = !1, node.key = this.startNodeAt(this.lastTokStart, this.lastTokStartLoc), node.key.name = keyName, this.finishNode(node.key, "Identifier");
            else
              this.parseClassElementName(node);
            if (this.parsePostMemberNameModifiers(node), this.isClassMethod() || this.ecmaVersion < 13 || this.type === tt.parenL || kind !== "method" || isGenerator || isAsync) {
              let isConstructor = !node.static && checkKeyName2(node, "constructor"), allowsDirectSuper = isConstructor && constructorAllowsSuper;
              if (isConstructor && kind !== "method")
                this.raise(node.key.start, "Constructor can't have get/set modifier");
              node.kind = isConstructor ? "constructor" : kind, this.parseClassMethod(node, isGenerator, isAsync, allowsDirectSuper);
            } else
              this.parseClassField(node);
            return node;
          }
        };
        if (node.declare)
          this.tsInAmbientContext(callParseClassMemberWithIsStatic);
        else
          callParseClassMemberWithIsStatic();
        return node;
      }
      isClassElementNameStart() {
        if (this.tsIsIdentifier())
          return !0;
        return super.isClassElementNameStart();
      }
      parseClassSuper(node) {
        if (super.parseClassSuper(node), node.superClass && (this.tsMatchLeftRelational() || this.match(tt.bitShift)))
          node.superTypeParameters = this.tsParseTypeArgumentsInExpression();
        if (this.eatContextual("implements"))
          node.implements = this.tsParseHeritageClause("implements");
      }
      parseFunctionParams(node) {
        let typeParameters = this.tsTryParseTypeParameters(this.tsParseConstModifier);
        if (typeParameters)
          node.typeParameters = typeParameters;
        super.parseFunctionParams(node);
      }
      parseVarId(decl, kind) {
        if (super.parseVarId(decl, kind), decl.id.type === "Identifier" && !this.hasPrecedingLineBreak() && this.value === "!" && this.eat(tt.prefix))
          decl.definite = !0;
        let type = this.tsTryParseTypeAnnotation();
        if (type)
          decl.id.typeAnnotation = type, this.resetEndLocation(decl.id);
      }
      parseArrowExpression(node, params, isAsync, forInit) {
        if (this.match(tt.colon))
          node.returnType = this.tsParseTypeAnnotation();
        let oldYieldPos = this.yieldPos, oldAwaitPos = this.awaitPos, oldAwaitIdentPos = this.awaitIdentPos;
        this.enterScope(functionFlags2(isAsync, !1) | acornScope.SCOPE_ARROW), this.initFunction(node);
        let oldMaybeInArrowParameters = this.maybeInArrowParameters;
        if (this.ecmaVersion >= 8)
          node.async = !!isAsync;
        return this.yieldPos = 0, this.awaitPos = 0, this.awaitIdentPos = 0, this.maybeInArrowParameters = !0, node.params = this.toAssignableList(params, !0), this.maybeInArrowParameters = !1, this.parseFunctionBody(node, !0, !1, forInit), this.yieldPos = oldYieldPos, this.awaitPos = oldAwaitPos, this.awaitIdentPos = oldAwaitIdentPos, this.maybeInArrowParameters = oldMaybeInArrowParameters, this.finishNode(node, "ArrowFunctionExpression");
      }
      parseYield(forInit) {
        if (!this.yieldPos)
          this.yieldPos = this.start;
        let node = this.startNode();
        this.next();
        let startsTypeScriptExpression = this.tsMatchLeftRelational();
        if (!(!this.match(tt.semi) && !this.canInsertSemicolon() && (this.match(tt.star) || this.type.startsExpr || startsTypeScriptExpression)))
          return node.delegate = !1, node.argument = null, this.finishNode(node, "YieldExpression");
        return node.delegate = this.eat(tt.star), node.argument = this.parseMaybeAssign(forInit), this.finishNode(node, "YieldExpression");
      }
      parseMaybeAssignOrigin(forInit, refDestructuringErrors, afterLeftParse) {
        if (this.isContextual("yield"))
          if (this.inGenerator)
            return this.parseYield(forInit);
          else
            this.exprAllowed = !1;
        let ownDestructuringErrors = !1, oldParenAssign = -1, oldTrailingComma = -1, oldDoubleProto = -1;
        if (refDestructuringErrors)
          oldParenAssign = refDestructuringErrors.parenthesizedAssign, oldTrailingComma = refDestructuringErrors.trailingComma, oldDoubleProto = refDestructuringErrors.doubleProto, refDestructuringErrors.parenthesizedAssign = refDestructuringErrors.trailingComma = -1;
        else
          refDestructuringErrors = new DestructuringErrors2, ownDestructuringErrors = !0;
        let startPos = this.start, startLoc = this.startLoc;
        if (this.type === tt.parenL || tokenIsIdentifier(this.type))
          this.potentialArrowAt = this.start, this.potentialArrowInForAwait = forInit === "await";
        let left = this.parseMaybeConditional(forInit, refDestructuringErrors);
        if (afterLeftParse)
          left = afterLeftParse.call(this, left, startPos, startLoc);
        if (this.type.isAssign) {
          let node = this.startNodeAt(startPos, startLoc);
          if (node.operator = this.value, this.type === tt.eq)
            left = this.toAssignable(left, !0, refDestructuringErrors, !0);
          if (!ownDestructuringErrors)
            refDestructuringErrors.parenthesizedAssign = refDestructuringErrors.trailingComma = refDestructuringErrors.doubleProto = -1;
          if (refDestructuringErrors.shorthandAssign >= left.start)
            refDestructuringErrors.shorthandAssign = -1;
          if (!this.maybeInArrowParameters)
            if (this.type === tt.eq)
              this.checkLValPattern(left);
            else
              this.checkLValSimple(left);
          if (node.left = left, this.next(), node.right = this.parseMaybeAssign(forInit), oldDoubleProto > -1)
            refDestructuringErrors.doubleProto = oldDoubleProto;
          return this.finishNode(node, "AssignmentExpression");
        } else if (ownDestructuringErrors)
          this.checkExpressionErrors(refDestructuringErrors, !0);
        if (oldParenAssign > -1)
          refDestructuringErrors.parenthesizedAssign = oldParenAssign;
        if (oldTrailingComma > -1)
          refDestructuringErrors.trailingComma = oldTrailingComma;
        return left;
      }
      parseMaybeAssign(forInit, refExpressionErrors, afterLeftParse) {
        let jsx, typeCast;
        if (options?.jsx && (this.matchJsx("jsxTagStart") || this.tsMatchLeftRelational())) {
          if (jsx = this.tryParse(() => this.parseMaybeAssignOrigin(forInit, refExpressionErrors, afterLeftParse)), !jsx.error)
            return jsx.node;
          let context = this.context, currentContext = context[context.length - 1], lastCurrentContext = context[context.length - 2];
          if (currentContext === acornTypeScript.tokContexts.tc_oTag && lastCurrentContext === acornTypeScript.tokContexts.tc_expr)
            this.parseEffects.pop(context), this.parseEffects.pop(context);
          else if (currentContext === acornTypeScript.tokContexts.tc_oTag || currentContext === acornTypeScript.tokContexts.tc_expr)
            this.parseEffects.pop(context);
        }
        if (!jsx?.error && !this.tsMatchLeftRelational())
          return this.parseMaybeAssignOrigin(forInit, refExpressionErrors, afterLeftParse);
        let typeParameters, arrow = this.tryParse((abort) => {
          typeParameters = this.tsParseTypeParameters(this.tsParseConstModifier);
          let expr = this.parseMaybeAssignOrigin(forInit, refExpressionErrors, afterLeftParse);
          if (expr.type !== "ArrowFunctionExpression" || expr.extra?.parenthesized)
            abort();
          if (typeParameters?.params.length !== 0)
            this.resetStartLocationFromNode(expr, typeParameters);
          return expr.typeParameters = typeParameters, expr;
        });
        if (!arrow.error && !arrow.aborted) {
          if (typeParameters)
            this.reportReservedArrowTypeParam(typeParameters);
          return arrow.node;
        }
        if (!jsx) {
          if (assert(!0), typeCast = this.tryParse(() => this.parseMaybeAssignOrigin(forInit, refExpressionErrors, afterLeftParse)), !typeCast.error)
            return typeCast.node;
        }
        if (jsx?.thrown)
          throw this.selectTryParseResult(jsx), jsx.error;
        if (arrow.thrown)
          throw this.selectTryParseResult(arrow), arrow.error;
        if (typeCast?.thrown)
          throw this.selectTryParseResult(typeCast), typeCast.error;
        throw jsx?.error || arrow.error || typeCast?.error;
      }
      parseAssignableListItem(allowModifiers) {
        let decorators = [];
        while (this.match(tokTypes.at))
          decorators.push(this.parseDecorator());
        let startPos = this.start, startLoc = this.startLoc, accessibility, readonly = !1, override = !1;
        if (allowModifiers !== void 0) {
          let modified = {};
          if (this.tsParseModifiers({
            modified,
            allowedModifiers: ["public", "private", "protected", "override", "readonly"]
          }), accessibility = modified.accessibility, override = modified.override, readonly = modified.readonly, allowModifiers === !1 && (accessibility || readonly || override))
            this.raise(startLoc.column, TypeScriptError.UnexpectedParameterModifier);
        }
        let left = this.parseMaybeDefault(startPos, startLoc);
        this.parseBindingListItem(left);
        let elt = this.parseMaybeDefault(left.start, left.loc.start, left);
        if (decorators.length)
          elt.decorators = decorators;
        if (accessibility || readonly || override) {
          let pp = this.startNodeAt(startPos, startLoc);
          if (accessibility)
            pp.accessibility = accessibility;
          if (readonly)
            pp.readonly = readonly;
          if (override)
            pp.override = override;
          if (elt.type !== "Identifier" && elt.type !== "AssignmentPattern")
            this.raise(pp.start, TypeScriptError.UnsupportedParameterPropertyKind);
          return pp.parameter = elt, this.finishNode(pp, "TSParameterProperty");
        }
        return elt;
      }
      checkLValInnerPattern(expr, bindingType = acornScope.BIND_NONE, checkClashes) {
        switch (expr.type) {
          case "TSParameterProperty":
            this.checkLValInnerPattern(expr.parameter, bindingType, checkClashes);
            break;
          default: {
            super.checkLValInnerPattern(expr, bindingType, checkClashes);
            break;
          }
        }
      }
      parseBindingListItem(param) {
        if (this.eat(tt.question)) {
          if (param.type !== "Identifier" && !this.isAmbientContext && !this.inType)
            this.raise(param.start, TypeScriptError.PatternIsOptional);
          param.optional = !0;
        }
        let type = this.tsTryParseTypeAnnotation();
        if (type)
          param.typeAnnotation = type;
        return this.resetEndLocation(param), param;
      }
      isAssignable(node, isBinding) {
        switch (node.type) {
          case "TSTypeCastExpression":
            return this.isAssignable(node.expression, isBinding);
          case "TSParameterProperty":
            return !0;
          case "Identifier":
          case "ObjectPattern":
          case "ArrayPattern":
          case "AssignmentPattern":
          case "RestElement":
            return !0;
          case "ObjectExpression": {
            let last = node.properties.length - 1;
            return node.properties.every((prop, i) => prop.type !== "ObjectMethod" && (i === last || prop.type !== "SpreadElement") && this.isAssignable(prop));
          }
          case "Property":
          case "ObjectProperty":
            return this.isAssignable(node.value);
          case "SpreadElement":
            return this.isAssignable(node.argument);
          case "ArrayExpression":
            return node.elements.every((element) => element === null || this.isAssignable(element));
          case "AssignmentExpression":
            return node.operator === "=";
          case "ParenthesizedExpression":
            return this.isAssignable(node.expression);
          case "MemberExpression":
          case "OptionalMemberExpression":
            return !isBinding;
          default:
            return !1;
        }
      }
      toAssignable(node, isBinding = !1, refDestructuringErrors = new DestructuringErrors2, preserveTypeScriptWrapper = !1) {
        switch (node.type) {
          case "ParenthesizedExpression":
            return this.toAssignableParenthesizedExpression(node, isBinding, refDestructuringErrors, preserveTypeScriptWrapper);
          case "TSAsExpression":
          case "TSSatisfiesExpression":
          case "TSNonNullExpression":
          case "TSTypeAssertion":
            if (isBinding)
              ;
            else
              this.raise(node.start, TypeScriptError.UnexpectedTypeCastInParameter);
            let expression = this.toAssignable(node.expression, isBinding, refDestructuringErrors, preserveTypeScriptWrapper);
            if (preserveTypeScriptWrapper)
              return node.expression = expression, node;
            return expression;
          case "MemberExpression":
            break;
          case "AssignmentExpression":
            if (!isBinding && node.left.type === "TSTypeCastExpression")
              node.left = this.typeCastToParameter(node.left);
            return super.toAssignable(node, isBinding, refDestructuringErrors);
          case "TSTypeCastExpression":
            return this.typeCastToParameter(node);
          default:
            return super.toAssignable(node, isBinding, refDestructuringErrors);
        }
        return node;
      }
      toAssignableParenthesizedExpression(node, isBinding, refDestructuringErrors, preserveTypeScriptWrapper = !1) {
        switch (node.expression.type) {
          case "TSAsExpression":
          case "TSSatisfiesExpression":
          case "TSNonNullExpression":
          case "TSTypeAssertion":
          case "ParenthesizedExpression":
            let expression = this.toAssignable(node.expression, isBinding, refDestructuringErrors, preserveTypeScriptWrapper);
            if (preserveTypeScriptWrapper)
              return node.expression = expression, node;
            return expression;
          default:
            return super.toAssignable(node, isBinding, refDestructuringErrors);
        }
      }
      parseBindingAtom() {
        switch (this.type) {
          case tt._this:
            return this.parseIdent(!0);
          default:
            return super.parseBindingAtom();
        }
      }
      shouldParseArrow(exprList) {
        let shouldParseArrowRes;
        if (this.match(tt.colon))
          shouldParseArrowRes = exprList.every((expr) => this.isAssignable(expr, !0));
        else
          shouldParseArrowRes = !this.canInsertSemicolon();
        if (shouldParseArrowRes) {
          if (this.match(tt.colon)) {
            let result = this.tryParse((abort) => {
              let returnType = this.tsParseTypeOrTypePredicateAnnotation(tt.colon);
              if (this.canInsertSemicolon() || !this.match(tt.arrow))
                abort();
              return returnType;
            });
            if (result.aborted)
              return this.shouldParseArrowReturnType = void 0, !1;
            if (!result.thrown)
              this.shouldParseArrowReturnType = result.node;
          }
          if (!this.match(tt.arrow))
            return this.shouldParseArrowReturnType = void 0, !1;
          return !0;
        }
        return this.shouldParseArrowReturnType = void 0, shouldParseArrowRes;
      }
      parseParenArrowList(startPos, startLoc, exprList, forInit) {
        let node = this.startNodeAt(startPos, startLoc);
        return node.returnType = this.shouldParseArrowReturnType, this.shouldParseArrowReturnType = void 0, this.parseArrowExpression(node, exprList, !1, forInit);
      }
      parseParenAndDistinguishExpression(canBeArrow, forInit) {
        let startPos = this.start, startLoc = this.startLoc, val, allowTrailingComma = this.ecmaVersion >= 8;
        if (this.ecmaVersion >= 6) {
          let oldMaybeInArrowParameters = this.maybeInArrowParameters;
          this.maybeInArrowParameters = !0, this.next();
          let innerStartPos = this.start, innerStartLoc = this.startLoc, exprList = [], first = !0, lastIsComma = !1, refDestructuringErrors = new DestructuringErrors2, oldYieldPos = this.yieldPos, oldAwaitPos = this.awaitPos, spreadStart;
          this.yieldPos = 0, this.awaitPos = 0;
          while (this.type !== tt.parenR)
            if (first ? first = !1 : this.expect(tt.comma), allowTrailingComma && this.afterTrailingComma(tt.parenR, !0)) {
              lastIsComma = !0;
              break;
            } else if (this.type === tt.ellipsis) {
              if (spreadStart = this.start, exprList.push(this.parseParenItem(this.parseRestBinding())), this.type === tt.comma)
                this.raise(this.start, "Comma is not permitted after the rest element");
              break;
            } else
              exprList.push(this.parseMaybeAssign(!1, refDestructuringErrors, this.parseParenItem));
          let innerEndPos = this.lastTokEnd, innerEndLoc = this.lastTokEndLoc;
          if (this.expect(tt.parenR), this.maybeInArrowParameters = oldMaybeInArrowParameters, canBeArrow && this.shouldParseArrow(exprList) && this.eat(tt.arrow))
            return this.checkPatternErrors(refDestructuringErrors, !1), this.checkYieldAwaitInDefaultParams(), this.yieldPos = oldYieldPos, this.awaitPos = oldAwaitPos, this.parseParenArrowList(startPos, startLoc, exprList, forInit);
          if (!exprList.length || lastIsComma)
            this.unexpected(this.lastTokStart);
          if (spreadStart)
            this.unexpected(spreadStart);
          if (this.checkExpressionErrors(refDestructuringErrors, !0), this.yieldPos = oldYieldPos || this.yieldPos, this.awaitPos = oldAwaitPos || this.awaitPos, exprList.length > 1)
            val = this.startNodeAt(innerStartPos, innerStartLoc), val.expressions = exprList, this.finishNodeAt(val, "SequenceExpression", innerEndPos, innerEndLoc);
          else
            val = exprList[0];
        } else
          val = this.parseParenExpression();
        if (this.options.preserveParens) {
          let par = this.startNodeAt(startPos, startLoc);
          return par.expression = val, this.finishNode(par, "ParenthesizedExpression");
        } else
          return val;
      }
      parseTaggedTemplateExpression(base, startPos, startLoc, optionalChainMember) {
        let node = this.startNodeAt(startPos, startLoc);
        if (node.tag = base, node.quasi = this.parseTemplate({ isTagged: !0 }), optionalChainMember)
          this.raise(startPos, "Tagged Template Literals are not allowed in optionalChain.");
        return this.finishNode(node, "TaggedTemplateExpression");
      }
      shouldParseAsyncArrow() {
        if (this.match(tt.colon)) {
          let result = this.tryParse((abort) => {
            let returnType = this.tsParseTypeOrTypePredicateAnnotation(tt.colon);
            if (this.canInsertSemicolon() || !this.match(tt.arrow))
              abort();
            return returnType;
          });
          if (result.aborted)
            return this.shouldParseAsyncArrowReturnType = void 0, !1;
          if (!result.thrown)
            return this.shouldParseAsyncArrowReturnType = result.node, !this.canInsertSemicolon() && this.eat(tt.arrow);
        } else
          return !this.canInsertSemicolon() && this.eat(tt.arrow);
      }
      parseSubscriptAsyncArrow(startPos, startLoc, exprList, forInit) {
        let arrN = this.startNodeAt(startPos, startLoc);
        return arrN.returnType = this.shouldParseAsyncArrowReturnType, this.shouldParseAsyncArrowReturnType = void 0, this.parseArrowExpression(arrN, exprList, !0, forInit);
      }
      parseExprList(close, allowTrailingComma, allowEmpty, refDestructuringErrors) {
        let elts = [], first = !0;
        while (!this.eat(close)) {
          if (!first) {
            if (this.expect(tt.comma), allowTrailingComma && this.afterTrailingComma(close))
              break;
          } else
            first = !1;
          let elt;
          if (allowEmpty && this.type === tt.comma)
            elt = null;
          else if (this.type === tt.ellipsis) {
            if (elt = this.parseSpread(refDestructuringErrors), this.maybeInArrowParameters && this.match(tt.colon))
              elt.typeAnnotation = this.tsParseTypeAnnotation();
            if (refDestructuringErrors && this.type === tt.comma && refDestructuringErrors.trailingComma < 0)
              refDestructuringErrors.trailingComma = this.start;
          } else
            elt = this.parseMaybeAssign(!1, refDestructuringErrors, this.parseParenItem);
          elts.push(elt);
        }
        return elts;
      }
      parseMaybeDecoratorArguments(expr) {
        let typeArguments = this.tsMatchLeftRelational() || this.match(tt.bitShift) ? this.tsParseTypeArgumentsInExpression() : void 0;
        if (this.eat(tt.parenL)) {
          let node = this.startNodeAtNode(expr);
          if (node.callee = expr, node.arguments = this.parseExprList(tt.parenR, !1), typeArguments)
            node.typeArguments = typeArguments;
          return this.finishNode(node, "CallExpression");
        }
        if (typeArguments) {
          let node = this.startNodeAtNode(expr);
          return node.expression = expr, node.typeArguments = typeArguments, this.finishNode(node, "TSInstantiationExpression");
        }
        return expr;
      }
      parseSubscript(base, startPos, startLoc, noCalls, maybeAsyncArrow, optionalChained, forInit) {
        let _optionalChained = optionalChained;
        if (!this.hasPrecedingLineBreak() && this.value === "!" && this.match(tt.prefix)) {
          this.exprAllowed = !1, this.next();
          let nonNullExpression = this.startNodeAt(startPos, startLoc);
          return nonNullExpression.expression = base, base = this.finishNode(nonNullExpression, "TSNonNullExpression"), base;
        }
        let isOptionalCall = !1;
        if (this.match(tt.questionDot) && this.lookaheadCharCode() === 60) {
          if (noCalls)
            return base;
          base.optional = !0, _optionalChained = isOptionalCall = !0, this.next();
        }
        if (this.tsMatchLeftRelational() || this.match(tt.bitShift)) {
          let missingParenErrorLoc, result = this.tsTryParseAndCatch(() => {
            if (!noCalls && this.atPossibleAsyncArrow(base)) {
              let asyncArrowFn = this.tsTryParseGenericAsyncArrowFunction(startPos, startLoc, forInit);
              if (asyncArrowFn)
                return base = asyncArrowFn, base;
            }
            let typeArguments = this.tsParseTypeArgumentsInExpression();
            if (!typeArguments)
              return base;
            if (isOptionalCall && !this.match(tt.parenL))
              return missingParenErrorLoc = this.curPosition(), base;
            if (tokenIsTemplate(this.type) || this.type === tt.backQuote) {
              let result2 = this.parseTaggedTemplateExpression(base, startPos, startLoc, _optionalChained);
              return result2.typeArguments = typeArguments, result2;
            }
            if (!noCalls && this.eat(tt.parenL)) {
              let refDestructuringErrors = new DestructuringErrors2, node2 = this.startNodeAt(startPos, startLoc);
              if (node2.callee = base, node2.arguments = this.parseExprList(tt.parenR, this.ecmaVersion >= 8, !1, refDestructuringErrors), this.tsCheckForInvalidTypeCasts(node2.arguments), node2.typeArguments = typeArguments, _optionalChained)
                node2.optional = isOptionalCall;
              return this.checkExpressionErrors(refDestructuringErrors, !0), base = this.finishNode(node2, "CallExpression"), base;
            }
            let tokenType = this.type;
            if (this.tsMatchRightRelational() || tokenType === tt.bitShift || tokenType !== tt.parenL && tokenCanStartExpression(tokenType) && !this.hasPrecedingLineBreak())
              return;
            let node = this.startNodeAt(startPos, startLoc);
            return node.expression = base, node.typeArguments = typeArguments, this.finishNode(node, "TSInstantiationExpression");
          });
          if (missingParenErrorLoc)
            this.unexpected(missingParenErrorLoc);
          if (result) {
            if (result.type === "TSInstantiationExpression" && (this.match(tt.dot) || this.match(tt.questionDot) && this.lookaheadCharCode() !== 40))
              this.raise(this.start, TypeScriptError.InvalidPropertyAccessAfterInstantiationExpression);
            return base = result, base;
          }
        }
        let optionalSupported = this.ecmaVersion >= 11, optional = optionalSupported && this.eat(tt.questionDot);
        if (noCalls && optional)
          this.raise(this.lastTokStart, "Optional chaining cannot appear in the callee of new expressions");
        let computed = this.eat(tt.bracketL);
        if (computed || optional && this.type !== tt.parenL && this.type !== tt.backQuote || this.eat(tt.dot)) {
          let node = this.startNodeAt(startPos, startLoc);
          if (node.object = base, computed)
            node.property = this.parseExpression(), this.expect(tt.bracketR);
          else if (this.type === tt.privateId && base.type !== "Super")
            node.property = this.parsePrivateIdent();
          else
            node.property = this.parseIdent(this.options.allowReserved !== "never");
          if (node.computed = !!computed, optionalSupported)
            node.optional = optional;
          base = this.finishNode(node, "MemberExpression");
        } else if (!noCalls && this.eat(tt.parenL)) {
          let oldMaybeInArrowParameters = this.maybeInArrowParameters;
          this.maybeInArrowParameters = !0;
          let refDestructuringErrors = new DestructuringErrors2, oldYieldPos = this.yieldPos, oldAwaitPos = this.awaitPos, oldAwaitIdentPos = this.awaitIdentPos;
          this.yieldPos = 0, this.awaitPos = 0, this.awaitIdentPos = 0;
          let exprList = this.parseExprList(tt.parenR, this.ecmaVersion >= 8, !1, refDestructuringErrors);
          if (maybeAsyncArrow && !optional && this.shouldParseAsyncArrow()) {
            if (this.checkPatternErrors(refDestructuringErrors, !1), this.checkYieldAwaitInDefaultParams(), this.awaitIdentPos > 0)
              this.raise(this.awaitIdentPos, "Cannot use 'await' as identifier inside an async function");
            this.yieldPos = oldYieldPos, this.awaitPos = oldAwaitPos, this.awaitIdentPos = oldAwaitIdentPos, base = this.parseSubscriptAsyncArrow(startPos, startLoc, exprList, forInit);
          } else {
            this.checkExpressionErrors(refDestructuringErrors, !0), this.yieldPos = oldYieldPos || this.yieldPos, this.awaitPos = oldAwaitPos || this.awaitPos, this.awaitIdentPos = oldAwaitIdentPos || this.awaitIdentPos;
            let node = this.startNodeAt(startPos, startLoc);
            if (node.callee = base, node.arguments = exprList, optionalSupported)
              node.optional = optional;
            base = this.finishNode(node, "CallExpression");
          }
          this.maybeInArrowParameters = oldMaybeInArrowParameters;
        } else if (this.type === tt.backQuote) {
          if (optional || _optionalChained)
            this.raise(this.start, "Optional chaining cannot appear in the tag of tagged template expressions");
          let node = this.startNodeAt(startPos, startLoc);
          node.tag = base, node.quasi = this.parseTemplate({ isTagged: !0 }), base = this.finishNode(node, "TaggedTemplateExpression");
        }
        return base;
      }
      parseGetterSetter(prop) {
        prop.kind = prop.key.name, this.parsePropertyName(prop);
        let typeParameters = this.tsTryParseTypeParameters(this.tsParseConstModifier);
        if (prop.value = this.parseMethod(!1), typeParameters)
          prop.value.typeParameters = typeParameters;
        let paramCount = prop.kind === "get" ? 0 : 1, firstParam = prop.value.params[0];
        if (paramCount = firstParam && this.isThisParam(firstParam) ? paramCount + 1 : paramCount, prop.value.params.length !== paramCount) {
          let start = prop.value.start;
          if (prop.kind === "get")
            this.raiseRecoverable(start, "getter should have no params");
          else
            this.raiseRecoverable(start, "setter should have exactly one param");
        } else if (prop.kind === "set" && prop.value.params[0].type === "RestElement")
          this.raiseRecoverable(prop.value.params[0].start, "Setter cannot use rest params");
      }
      parsePropertyValue(prop, isPattern, isGenerator, isAsync, startPos, startLoc, refDestructuringErrors, containsEsc) {
        if (this.tsMatchLeftRelational()) {
          if (isPattern)
            this.unexpected();
          prop.kind = "init", prop.method = !0;
          let typeParameters = this.tsTryParseTypeParameters(this.tsParseConstModifier);
          if (prop.value = this.parseMethod(isGenerator, isAsync), typeParameters)
            prop.value.typeParameters = typeParameters;
          return;
        }
        return super.parsePropertyValue(prop, isPattern, isGenerator, isAsync, startPos, startLoc, refDestructuringErrors, containsEsc);
      }
      parseProperty(isPattern, refDestructuringErrors) {
        if (!isPattern) {
          let decorators = [];
          if (this.match(tokTypes.at))
            while (this.match(tokTypes.at))
              decorators.push(this.parseDecorator());
          let property = super.parseProperty(isPattern, refDestructuringErrors);
          if (property.type === "SpreadElement") {
            if (decorators.length)
              this.raise(property.start, DecoratorsError.SpreadElementDecorator);
          }
          if (decorators.length)
            property.decorators = decorators, decorators = [];
          return property;
        }
        return super.parseProperty(isPattern, refDestructuringErrors);
      }
      parseCatchClauseParam() {
        let param = this.parseBindingAtom(), simple = param.type === "Identifier";
        this.enterScope(simple ? acornScope.SCOPE_SIMPLE_CATCH : 0), this.checkLValPattern(param, simple ? acornScope.BIND_SIMPLE_CATCH : acornScope.BIND_LEXICAL);
        let type = this.tsTryParseTypeAnnotation();
        if (type)
          param.typeAnnotation = type, this.resetEndLocation(param);
        return this.expect(tt.parenR), param;
      }
      parseClass(node, isStatement) {
        let oldInAbstractClass = this.inAbstractClass;
        this.inAbstractClass = !!node.abstract;
        try {
          this.next(), this.takeDecorators(node);
          let oldStrict = this.strict;
          this.strict = !0, this.parseClassId(node, isStatement), this.parseClassSuper(node);
          let privateNameMap = this.enterClassBody(), classBody = this.startNode(), hadConstructor = !1;
          classBody.body = [];
          let decorators = [];
          this.expect(tt.braceL);
          while (this.type !== tt.braceR) {
            if (this.match(tokTypes.at)) {
              decorators.push(this.parseDecorator());
              continue;
            }
            let element = this.parseClassElement(node.superClass !== null);
            if (decorators.length)
              element.decorators = decorators, this.resetStartLocationFromNode(element, decorators[0]), decorators = [];
            if (element) {
              if (classBody.body.push(element), element.type === "MethodDefinition" && element.kind === "constructor" && element.value.type === "FunctionExpression") {
                if (hadConstructor)
                  this.raiseRecoverable(element.start, "Duplicate constructor in the same class");
                if (hadConstructor = !0, element.decorators && element.decorators.length > 0)
                  this.raise(element.start, DecoratorsError.DecoratorConstructor);
              } else if (element.key && element.key.type === "PrivateIdentifier" && element.value?.type !== "TSDeclareMethod") {
                let privateName = element.key.name;
                if (this.parseEffects.modify(privateNameMap, privateName, (current) => resolvePrivateNameConflict(current, element)))
                  this.raiseRecoverable(element.key.start, `Identifier '#${privateName}' has already been declared`);
              }
            }
          }
          if (this.strict = oldStrict, this.next(), decorators.length)
            this.raise(this.start, DecoratorsError.TrailingDecorator);
          return node.body = this.finishNode(classBody, "ClassBody"), this.exitClassBody(), this.finishNode(node, isStatement ? "ClassDeclaration" : "ClassExpression");
        } finally {
          this.inAbstractClass = oldInAbstractClass;
        }
      }
      parseClassFunctionParams() {
        let typeParameters = this.tsTryParseTypeParameters(), params = this.parseBindingList(tt.parenR, !1, this.ecmaVersion >= 8, !0);
        if (typeParameters)
          params.typeParameters = typeParameters;
        return params;
      }
      parseMethod(isGenerator, isAsync, allowDirectSuper, inClassScope, method) {
        let node = this.startNode(), oldYieldPos = this.yieldPos, oldAwaitPos = this.awaitPos, oldAwaitIdentPos = this.awaitIdentPos;
        if (this.initFunction(node), this.ecmaVersion >= 6)
          node.generator = isGenerator;
        if (this.ecmaVersion >= 8)
          node.async = !!isAsync;
        if (this.yieldPos = 0, this.awaitPos = 0, this.awaitIdentPos = 0, this.enterScope(functionFlags2(isAsync, node.generator) | acornScope.SCOPE_SUPER | (allowDirectSuper ? acornScope.SCOPE_DIRECT_SUPER : 0)), this.expect(tt.parenL), node.params = this.parseClassFunctionParams(), this.checkYieldAwaitInDefaultParams(), this.parseFunctionBody(node, !1, !0, !1, {
          isClassMethod: inClassScope
        }), this.yieldPos = oldYieldPos, this.awaitPos = oldAwaitPos, this.awaitIdentPos = oldAwaitIdentPos, method && method.abstract) {
          if (!!node.body) {
            let { key } = method;
            this.raise(method.start, TypeScriptError.AbstractMethodHasImplementation({
              methodName: key.type === "Identifier" && !method.computed ? key.name : `[${this.input.slice(key.start, key.end)}]`
            }));
          }
        }
        return this.finishNode(node, "FunctionExpression");
      }
      static parse(input, options2) {
        if (options2.locations === !1)
          throw Error("You have to enable options.locations while using acorn-typescript");
        else
          options2.locations = !0;
        let parser = new this(options2, input);
        if (dts)
          parser.isAmbientContext = !0;
        return parser.parse();
      }
      static parseExpressionAt(input, pos, options2) {
        if (options2.locations === !1)
          throw Error("You have to enable options.locations while using acorn-typescript");
        else
          options2.locations = !0;
        let parser = new this(options2, input, pos);
        if (dts)
          parser.isAmbientContext = !0;
        return parser.nextToken(), parser.parseExpression();
      }
      parseImportSpecifier() {
        if (this.ts_isContextual(tokTypes.type)) {
          let node = this.startNode();
          return node.imported = this.parseModuleExportName(), this.parseTypeOnlyImportExportSpecifier(node, !0, this.importOrExportOuterKind === "type"), this.finishNode(node, "ImportSpecifier");
        } else {
          let node = super.parseImportSpecifier();
          return node.importKind = "value", node;
        }
      }
      parseExportSpecifier(exports) {
        let isMaybeTypeOnly = this.ts_isContextual(tokTypes.type);
        if (!this.match(tt.string) && isMaybeTypeOnly) {
          let node = this.startNode();
          return node.local = this.parseModuleExportName(), this.parseTypeOnlyImportExportSpecifier(node, !1, this.importOrExportOuterKind === "type"), this.finishNode(node, "ExportSpecifier"), this.checkExport(exports, node.exported, node.exported.start), node;
        } else {
          let node = super.parseExportSpecifier(exports);
          return node.exportKind = "value", node;
        }
      }
      parseTypeOnlyImportExportSpecifier(node, isImport, isInTypeOnlyImportExport) {
        let leftOfAsKey = isImport ? "imported" : "local", rightOfAsKey = isImport ? "local" : "exported", leftOfAs = node[leftOfAsKey], rightOfAs, hasTypeSpecifier = !1, canParseAsKeyword = !0, loc = leftOfAs.start;
        if (this.isContextual("as")) {
          let firstAs = this.parseIdent();
          if (this.isContextual("as")) {
            let secondAs = this.parseIdent();
            if (tokenIsKeywordOrIdentifier(this.type))
              hasTypeSpecifier = !0, leftOfAs = firstAs, rightOfAs = isImport ? this.parseIdent() : this.parseModuleExportName(), canParseAsKeyword = !1;
            else
              rightOfAs = secondAs, canParseAsKeyword = !1;
          } else if (tokenIsKeywordOrIdentifier(this.type))
            canParseAsKeyword = !1, rightOfAs = isImport ? this.parseIdent() : this.parseModuleExportName();
          else
            hasTypeSpecifier = !0, leftOfAs = firstAs;
        } else if (tokenIsKeywordOrIdentifier(this.type))
          if (hasTypeSpecifier = !0, isImport) {
            if (leftOfAs = super.parseIdent(!0), !this.isContextual("as"))
              this.checkUnreserved(leftOfAs);
          } else
            leftOfAs = this.parseModuleExportName();
        if (hasTypeSpecifier && isInTypeOnlyImportExport)
          this.raise(loc, isImport ? TypeScriptError.TypeModifierIsUsedInTypeImports : TypeScriptError.TypeModifierIsUsedInTypeExports);
        node[leftOfAsKey] = leftOfAs, node[rightOfAsKey] = rightOfAs;
        let kindKey = isImport ? "importKind" : "exportKind";
        if (node[kindKey] = hasTypeSpecifier ? "type" : "value", canParseAsKeyword && this.eatContextual("as"))
          node[rightOfAsKey] = isImport ? this.parseIdent() : this.parseModuleExportName();
        if (!node[rightOfAsKey])
          node[rightOfAsKey] = this.copyNode(node[leftOfAsKey]);
        if (isImport)
          this.checkLValSimple(node[rightOfAsKey], acornScope.BIND_LEXICAL);
      }
      raiseCommonCheck(pos, message, recoverable) {
        switch (message) {
          case "Comma is not permitted after the rest element":
            if (this.isAmbientContext && this.match(tt.comma) && this.lookaheadCharCode() === 41) {
              this.next();
              return;
            } else
              return super.raise(pos, message);
        }
        return recoverable ? super.raiseRecoverable(pos, message) : super.raise(pos, message);
      }
      raiseRecoverable(pos, message) {
        return this.raiseCommonCheck(pos, message, !0);
      }
      raise(pos, message) {
        return this.raiseCommonCheck(pos, message, !0);
      }
      updateContext(prevType) {
        let { type } = this;
        if (type == tt.braceL) {
          var curContext = this.curContext();
          if (curContext == tsTokContexts.tc_oTag)
            this.parseEffects.append(this.context, tokContexts.b_expr);
          else if (curContext == tsTokContexts.tc_expr)
            this.parseEffects.append(this.context, tokContexts.b_tmpl);
          else
            super.updateContext(prevType);
          this.exprAllowed = !0;
        } else if (type === tt.slash && prevType === tokTypes.jsxTagStart)
          this.parseEffects.truncate(this.context, this.context.length - 2), this.parseEffects.append(this.context, tsTokContexts.tc_cTag), this.exprAllowed = !1;
        else
          return super.updateContext(prevType);
      }
      jsx_parseOpeningElementAt(startPos, startLoc) {
        let node = this.startNodeAt(startPos, startLoc), nodeName = this.jsx_parseElementName();
        if (nodeName)
          node.name = nodeName;
        if (this.match(tt.relational) || this.match(tt.bitShift)) {
          let typeArguments = this.tsTryParseAndCatch(() => this.tsParseTypeArgumentsInExpression());
          if (typeArguments)
            node.typeArguments = typeArguments;
        }
        node.attributes = [];
        while (this.type !== tt.slash && this.type !== tokTypes.jsxTagEnd)
          node.attributes.push(this.jsx_parseAttribute());
        return node.selfClosing = this.eat(tt.slash), this.expect(tokTypes.jsxTagEnd), this.finishNode(node, nodeName ? "JSXOpeningElement" : "JSXOpeningFragment");
      }
      enterScope(flags) {
        let isTypeScriptModule = flags === TS_SCOPE_TS_MODULE;
        if (isTypeScriptModule)
          this.parseEffects.append(this.importsStack, []);
        let acornFlags = isTypeScriptModule ? flags | acornScope.SCOPE_CLASS_STATIC_BLOCK : flags;
        super.enterScope(acornFlags);
        let scope = super.currentScope();
        scope.types = [], scope.enums = [], scope.constEnums = [], scope.classes = [], scope.exportOnlyBindings = [];
      }
      exitScope() {
        if (super.currentScope().flags & TS_SCOPE_TS_MODULE)
          this.parseEffects.pop(this.importsStack);
        super.exitScope();
      }
      hasImport(name, allowShadow) {
        let len = this.importsStack.length;
        if (this.importsStack[len - 1].indexOf(name) > -1)
          return !0;
        if (!allowShadow && len > 1) {
          for (let i = 0;i < len - 1; i++)
            if (this.importsStack[i].indexOf(name) > -1)
              return !0;
        }
        return !1;
      }
      maybeExportDefined(scope, name) {
        if (this.inModule && scope.flags & acornScope.SCOPE_TOP)
          this.parseEffects.remove(this.undefinedExports, name);
      }
      declareName(name, bindingType, pos) {
        if (bindingType & acornScope.BIND_FLAGS_TS_IMPORT) {
          if (this.hasImport(name, !0))
            this.raise(pos, `Identifier '${name}' has already been declared.`);
          this.parseEffects.append(this.importsStack[this.importsStack.length - 1], name);
          return;
        }
        let scope = this.currentScope();
        if (bindingType & acornScope.BIND_FLAGS_TS_EXPORT_ONLY) {
          this.maybeExportDefined(scope, name), this.parseEffects.append(scope.exportOnlyBindings, name);
          return;
        }
        if (bindingType === acornScope.BIND_TS_TYPE || bindingType === acornScope.BIND_TS_INTERFACE) {
          if (bindingType === acornScope.BIND_TS_TYPE && scope.types.includes(name))
            this.raise(pos, `type '${name}' has already been declared.`);
          this.parseEffects.append(scope.types, name);
        } else if (bindingType & acornScope.BIND_FLAGS_TS_ENUM) {
          if (scope.enums.includes(name))
            return;
          super.declareName(name, acornScope.BIND_LEXICAL, pos);
        } else
          super.declareName(name, bindingType, pos);
        if (bindingType & acornScope.BIND_FLAGS_TS_ENUM)
          this.parseEffects.append(scope.enums, name);
        if (bindingType & acornScope.BIND_FLAGS_TS_CONST_ENUM)
          this.parseEffects.append(scope.constEnums, name);
        if (bindingType & acornScope.BIND_FLAGS_CLASS)
          this.parseEffects.append(scope.classes, name);
      }
      checkLocalExport(id) {
        let { name } = id;
        if (this.hasImport(name))
          return;
        let len = this.scopeStack.length;
        for (let i = len - 1;i >= 0; i--) {
          let scope = this.scopeStack[i];
          if (scope.types.indexOf(name) > -1 || scope.exportOnlyBindings.indexOf(name) > -1)
            return;
        }
        super.checkLocalExport(id);
      }
    }
    return TypeScriptParser;
  };
}

// src/compile.ts
import { extname } from "path";

// src/mdx.ts
var MAX_PAGE = 131072, MAX_PARTS = 2000, MAX_BLOCKS = 40, PAGE_PARTS = [
  "Ask",
  "Blocks",
  "Button",
  "Capture",
  "Chart",
  "Grid",
  "Heading",
  "Image",
  "Item",
  "Stat",
  "Stats",
  "Tab",
  "Table",
  "Tabs",
  "Text"
], WIDGET_PARTS = ["Widget", "Face", "Picture", "Figure", "Draw", "Code", "Row", "Size"], JSX = Parser.extend(tsPlugin({ jsx: {} }));

class PageError extends Error {
  problems;
  constructor(problems) {
    super(problems[0]?.message ?? "the page cannot be read");
    this.problems = problems;
  }
}
var COMMENT = /^\{(?:\s|\/\*(?:[^*]|\*(?!\/))*\*\/)*\}/, lines = (s) => `
`.repeat(s.split(`
`).length - 1);

class Page {
  #src;
  #at = 0;
  #parts = 0;
  constructor(src) {
    this.#src = src;
  }
  fail(at, message) {
    let before = this.#src.slice(0, at).split(`
`), column = (before.at(-1)?.length ?? 0) + 1;
    throw new PageError([{ file: "", line: before.length, column, severity: "error", message }]);
  }
  head(check) {
    let end = 0;
    for (let blocks = 0;; blocks++) {
      let start = end + (/^\s*/.exec(this.#src.slice(end))?.[0].length ?? 0);
      if (!/^(import|export)\b/.test(this.#src.slice(start, start + 7)))
        break;
      if (blocks === MAX_BLOCKS)
        this.fail(start, "a page starts with at most 40 blocks of code; import the rest");
      let line = this.#src.slice(0, start).split(`
`).length, first, stop = start;
      for (;; ) {
        let gap = /\r?\n[ \t]*\r?\n/g;
        gap.lastIndex = stop;
        let blank = gap.exec(this.#src);
        stop = blank ? blank.index + blank[0].length : this.#src.length;
        let problems = check(this.#src.slice(start, stop), line);
        if (problems.length === 0)
          break;
        if (first ??= problems, !blank || ++this.#parts > MAX_PARTS)
          throw new PageError(first);
      }
      end = stop;
    }
    return this.#at = end, this.#src.slice(0, end);
  }
  #expression(from) {
    if (++this.#parts > MAX_PARTS)
      this.fail(from, "a page holds at most 2000 expressions");
    let node;
    try {
      node = JSX.parseExpressionAt(this.#src, from, { ecmaVersion: "latest", sourceType: "module", locations: !0 });
    } catch (e) {
      let at = e.pos ?? from;
      return this.fail(Math.max(at, from), e.message.replace(/ \(\d+:\d+\)$/, ""));
    }
    let rest = /^(?:\s|\/\*[^]*?\*\/|\/\/[^\n]*)*/.exec(this.#src.slice(node.end))?.[0].length ?? 0;
    if (this.#src[node.end + rest] !== "}")
      this.fail(node.end, "an expression ends with }");
    return node.end + rest + 1;
  }
  #tag(from) {
    for (let i = from + 1;i < this.#src.length; i++) {
      let c = this.#src[i];
      if (c === ">")
        return i + 1;
      if (c === '"' || c === "'") {
        let end = this.#src.indexOf(c, i + 1);
        if (end < 0)
          break;
        i = end;
      } else if (c === "{") {
        let spread = /^\s*\.\.\./.exec(this.#src.slice(i + 1, i + 200))?.[0].length ?? 0;
        i = this.#expression(i + 1 + spread) - 1;
      }
    }
    return this.fail(from, "this tag is not closed with >");
  }
  body() {
    let src = this.#src, out = "", run = [], text = "", blank = !0, say = () => {
      if (text !== "")
        run.push(`$lit(${JSON.stringify(text)})${lines(text)}`);
      blank &&= text.trim() === "", text = "";
    }, flush = () => {
      let gap = lines(text);
      say(), out += blank ? gap : `{$md(${run.join(",")})}`, run = [], blank = !0;
    }, i = this.#at;
    while (i < src.length) {
      let c = src[i] ?? "", fence = i === 0 || src[i - 1] === `
` ? /^[ \t]*(`{3,}|~{3,})[^\n]*(?:\n|$)/.exec(src.slice(i, i + 400)) : null;
      if (fence) {
        let close = new RegExp(`\\n[ \\t]*${fence[1]}[ \\t]*(?=\\n|$)`, "g");
        close.lastIndex = i + fence[0].length - 1;
        let end = close.exec(src), stop = end ? end.index + end[0].length : src.length;
        text += src.slice(i, stop), i = stop;
      } else if (c === "`") {
        let ticks = /^`+/.exec(src.slice(i, i + 20))?.[0] ?? c, para = src.indexOf(`

`, i), end = src.indexOf(ticks, i + ticks.length), stop = end < 0 || para >= 0 && end > para ? i + ticks.length : end + ticks.length;
        text += src.slice(i, stop), i = stop;
      } else if (c === "\\")
        text += src.slice(i, i + 2), i += 2;
      else if (c === "{") {
        let comment = COMMENT.exec(src.slice(i));
        if (comment) {
          text += lines(comment[0]), i += comment[0].length;
          continue;
        }
        let stop = this.#expression(i + 1);
        say(), run.push(`(${src.slice(i + 1, stop - 1)})`), blank = !1, i = stop;
      } else if (c === "<" && /^<(?:\/?[A-Z]|\/?>)/.test(src.slice(i, i + 3))) {
        flush();
        let stop = this.#tag(i);
        out += src.slice(i, stop), i = stop;
      } else if (c === "<" && /^<[/!]?[a-z!-]/.test(src.slice(i, i + 3)) && !/^<[a-z]+:\/\//.test(src.slice(i, i + 20)))
        this.fail(i, "HTML is not drawn on a page; write Markdown or a part of popcan/pages, or \\< for the sign itself");
      else
        text += c, i++;
    }
    return flush(), out;
  }
}
function toTsx(src, check) {
  let p = new Page(src);
  if (Buffer.byteLength(src) > MAX_PAGE)
    p.fail(0, "a page has at most 128 KiB");
  if (/^---\s*\n/.test(src))
    p.fail(0, "front matter is not read; export const page = definePage({ title }) says the same");
  let head = p.head(check);
  if (!/\bexport\s+const\s+page\b/.test(head))
    p.fail(0, "a page starts with: export const page = definePage({ title })");
  let body = p.body(), open = `;export default $page(page, ({ data, config, clock, weather, params }) => { const { ${[...PAGE_PARTS, ...WIDGET_PARTS].filter((name) => !new RegExp(`\\b${name}\\b`).test(head)).join(", ")} } = $ui; return <>`;
  return `import { $page, $md, $lit, $ui } from "popcan/pages";${head}${open}${body}</>})`;
}

// src/natives.ts
var { mkdirSync, readSync, writeFileSync, writeSync } = process.getBuiltinModule("node:fs"), { builtinModules } = process.getBuiltinModule("node:module");

// src/wire.ts
var VERSION = 2, MIN_VERSION = 1, MAX_FRAME = 33554432;

class Failure extends Error {
  wire;
  constructor(wire) {
    super(wire.text);
    this.wire = wire;
  }
}
var TEXT = {
  compile: "compile error",
  timeout: "time limit reached",
  capability: "capability not granted",
  notFound: "not found",
  script: "script error",
  tooLarge: "limit exceeded",
  panic: "internal failure",
  pending: "promise never settled",
  badPath: "bad module path",
  describe: "host call during describe",
  mutates: "mutating call from a function not marked mutates",
  invalid: "value does not match the schema",
  checkpoint: "checkpoint failed"
};
function failure(kinds, detail = "") {
  let list = Array.isArray(kinds) ? kinds : [kinds], text = list.map((k) => `scripthost: ${TEXT[k]}`).join(": ");
  return new Failure({ text: detail === "" ? text : `${text}: ${detail}`, kinds: list });
}

class Channel {
  #in;
  #out;
  constructor(input = 0, output = 1) {
    this.#in = input, this.#out = output;
  }
  #fill(buf) {
    for (let n = 0;n < buf.length; ) {
      let got = readSync(this.#in, buf, n, buf.length - n, null);
      if (got === 0)
        process.exit(0);
      n += got;
    }
  }
  read() {
    let head = new Uint8Array(4);
    this.#fill(head);
    let size = new DataView(head.buffer).getUint32(0);
    if (size > MAX_FRAME)
      throw failure("panic", "frame");
    let body = new Uint8Array(size);
    return this.#fill(body), JSON.parse((/* @__PURE__ */ new TextDecoder()).decode(body));
  }
  send(m) {
    let body = (/* @__PURE__ */ new TextEncoder()).encode(JSON.stringify(m));
    if (body.length > MAX_FRAME)
      throw failure("tooLarge", m.kind === "done" ? "result" : "arguments");
    let frame = new Uint8Array(4 + body.length);
    new DataView(frame.buffer).setUint32(0, body.length), frame.set(body, 4);
    for (let n = 0;n < frame.length; )
      try {
        n += writeSync(this.#out, frame, n);
      } catch (e) {
        if (e.code !== "EAGAIN")
          throw e;
        Bun.sleepSync(1);
      }
  }
  ask(m) {
    this.send(m);
    let r = this.read();
    if (r.err)
      throw new Failure(r.err);
    return r;
  }
}
function clip(s, max) {
  return s.length <= max ? s : s.slice(0, max);
}

// src/compile.ts
var LOADERS = {
  ".ts": "ts",
  ".tsx": "tsx",
  ".mdx": "tsx",
  ".js": "js",
  ".mjs": "js",
  ".cjs": "js"
}, transpilers = /* @__PURE__ */ new Map;
function transpiler(name) {
  let loader = LOADERS[extname(name)] ?? "ts", t = transpilers.get(loader);
  if (!t)
    t = new Bun.Transpiler({ loader, macro: !1 }), transpilers.set(loader, t);
  return t;
}
function located(e) {
  if (e instanceof AggregateError)
    return e.errors.flatMap(located);
  if (typeof e !== "object" || e === null || !("message" in e))
    return [{ message: String(e), position: null }];
  let position = "position" in e ? e.position : null;
  return [{ message: String(e.message), position }];
}
function problemsFrom(file, e) {
  let seen = /* @__PURE__ */ new Set, out = [];
  for (let { message, position } of located(e)) {
    let p = {
      file,
      line: Math.max(position?.line ?? 1, 1),
      column: Math.max(position?.column ?? 1, 1),
      severity: "error",
      message: /call stack|stack space/i.test(message) ? "This file is nested too deeply" : message
    };
    if (seen.has(p.line))
      continue;
    seen.add(p.line), out.push(p);
  }
  return out;
}
function compileFailure(file, problems) {
  let messages = problems.slice(0, 5).map((p) => `${p.file}:${p.line}:${p.column}: ${p.message}`);
  return new Failure({
    text: `scripthost: compile ${file}: ${messages.join("; ")}`,
    kinds: ["compile"],
    compile: { file, messages, problems }
  });
}
function jsonProblem(file, src, e) {
  let lo = 0, hi = src.length;
  if (e instanceof Error && /EOF/.test(e.message))
    lo = hi;
  let message = e instanceof Error ? e.message.replace(/^JSON Parse error: /, "") : "invalid JSON", failsEarly = (end) => {
    try {
      return JSON.parse(src.slice(0, end)), !1;
    } catch (cut) {
      return cut instanceof Error && cut.message === e.message;
    }
  };
  while (lo < hi) {
    let mid = lo + hi >> 1;
    if (failsEarly(mid))
      hi = mid;
    else
      lo = mid + 1;
  }
  let before = src.slice(0, Math.min(lo, src.length)).split(`
`);
  return { file, line: before.length, column: (before.at(-1)?.length ?? 0) + 1, severity: "error", message };
}
function compileProblems(file, src) {
  if (extname(file) === ".json")
    try {
      return JSON.parse(src), [];
    } catch (e) {
      return [jsonProblem(file, src, e)];
    }
  try {
    return transpiler(file).transformSync(codeOf(file, src)), [];
  } catch (e) {
    if (e instanceof PageError)
      return e.problems.map((p) => Object.assign(p, { file }));
    return problemsFrom(file, e);
  }
}
function codeOf(file, src) {
  if (extname(file) !== ".mdx")
    return src;
  return toTsx(src, (code, line) => {
    try {
      return transpiler(".tsx").transformSync(code), [];
    } catch (e) {
      return problemsFrom(file, e).map((p) => Object.assign(p, { line: p.line + line - 1 }));
    }
  });
}
var hasElements = (file) => [".tsx", ".mdx"].includes(extname(file)), writtenAs = (file) => extname(file) === ".mdx" ? `${file}.tsx` : file, REACT = /* @__PURE__ */ new Set(["react", "react/jsx-runtime", "react/jsx-dev-runtime"]), JSX2 = "/** @jsxRuntime automatic @jsxImportSource popcan */";
function loadable(file, src) {
  return hasElements(file) ? JSX2 + codeOf(file, src) : src;
}
function importsOf(file, src) {
  if (extname(file) === ".json")
    return [];
  try {
    return transpiler(file).scanImports(codeOf(file, src)).map((i) => i.path).filter((p) => !(REACT.has(p) && hasElements(file) && !/["'`]react/.test(src)));
  } catch {
    throw failure("compile", file);
  }
}
var SDK_IMPORT = /import\s*\{([^}]{0,4000})\}\s*from\s*["']popcan/g;
function sdkNames(src) {
  return [...src.matchAll(SDK_IMPORT)].flatMap(([, names = ""]) => names.split(",").map((n) => n.trim().split(/\s/)[0] ?? ""));
}

// src/paths.ts
import { posix } from "path";
var IMPORT_HINT = `the SDK module is "popcan" (import { fn, s, devices } from "popcan") and the skill's own files are imported with ./ or ../`, ENDINGS = ["", ".ts", ".tsx", ".js", "/index.ts", ".json"];
function cleanPath(p) {
  let clean = posix.normalize(p);
  if (p === "" || p.length > 200 || /[\\\0:]/.test(p) || p.startsWith("/") || clean.split("/").some((seg) => seg === "" || seg.startsWith(".")))
    throw failure("badPath");
  return clean;
}
function isRelative(spec) {
  return spec.startsWith("./") || spec.startsWith("../");
}
function findFile(clean, has) {
  return ENDINGS.map((end) => clean + end).find(has);
}
function resolveEntry(entry, has) {
  let found = findFile(cleanPath(entry), has);
  if (found === void 0)
    throw failure("notFound", `module "${entry.slice(0, 100)}" is not a file of the skill`);
  return found;
}
function resolveImport(spec, from, has) {
  let shown = `module "${spec.slice(0, 100)}" imported by ${from}`;
  if (!isRelative(spec))
    throw failure(["script", "notFound"], `${shown}; ${IMPORT_HINT}`);
  let found = findFile(cleanPath(posix.join(posix.dirname(from), spec)), has);
  if (found === void 0)
    throw failure(["script", "notFound"], `${shown} is not a file of the skill`);
  return found;
}

// src/ast.ts
var SOURCE = /\.(ts|tsx|js|mjs|cjs|mdx)$/, TEST = /\.test\.(ts|tsx|js)$/, EXPRESSIONS = /* @__PURE__ */ new Set([
  "TSAsExpression",
  "TSSatisfiesExpression",
  "TSNonNullExpression",
  "TSTypeAssertion",
  "TSInstantiationExpression",
  "ChainExpression",
  "ParenthesizedExpression"
]), VALUES = /* @__PURE__ */ new Set([
  ...EXPRESSIONS,
  "TSEnumDeclaration",
  "TSEnumBody",
  "TSEnumMember",
  "TSModuleDeclaration",
  "TSModuleBlock",
  "TSParameterProperty",
  "TSExportAssignment"
]), TYPES = /* @__PURE__ */ new Set([
  "typeAnnotation",
  "returnType",
  "typeParameters",
  "typeArguments",
  "superTypeParameters",
  "superTypeArguments",
  "implements",
  "loc"
]), TypeScript = Parser.extend(tsPlugin()), TypeScriptJSX = Parser.extend(tsPlugin({ jsx: {} }));
function isNode(v) {
  return typeof v === "object" && v !== null && typeof v.type === "string";
}
function lintable(name, src, limits) {
  if (!SOURCE.test(name) && !name.endsWith(".json"))
    return !1;
  try {
    cleanPath(name);
  } catch {
    return !1;
  }
  return Buffer.byteLength(src) <= limits.sourceBytes;
}
function parseFiles(files, limits) {
  let out = /* @__PURE__ */ new Map;
  for (let name of Object.keys(files).toSorted()) {
    let src = files[name] ?? "";
    if (!SOURCE.test(name) || TEST.test(name) || !lintable(name, src, limits))
      continue;
    let problems = compileProblems(name, src);
    if (problems.length > 0)
      throw compileFailure(name, problems);
    let code = codeOf(name, src);
    out.set(name, { name, src: code, program: parse2(name, code) });
  }
  return out;
}
function commentsOf(name, src) {
  let out = [];
  try {
    parse2(name, src, (_block, body, _start, _end, at) => {
      out.push({ line: at?.line ?? 1, lines: body.split(`
`).filter((r) => r.trim() !== "").length || 1 });
    });
  } catch {
    return [];
  }
  return out;
}
function parse2(name, src, onComment) {
  let parser = hasElements(name) ? TypeScriptJSX : TypeScript;
  try {
    return parser.parse(src, {
      ecmaVersion: "latest",
      sourceType: "module",
      locations: !0,
      allowHashBang: !0,
      ...onComment === void 0 ? {} : { onComment }
    });
  } catch (e) {
    let at = e.loc, message = e.message.replace(/ \(\d+:\d+\)$/, "");
    if (/stack/i.test(message))
      throw failure("tooLarge", "nested too deeply");
    throw compileFailure(name, [
      { file: name, line: at?.line ?? 1, column: (at?.column ?? 0) + 1, severity: "error", message }
    ]);
  }
}

class Budget {
  #left;
  constructor(steps) {
    this.#left = steps;
  }
  spend() {
    if (--this.#left < 0)
      throw failure("tooLarge", "too much code to check");
  }
}
function skipped(n, key) {
  if (TYPES.has(key))
    return !0;
  if (n.computed === !0)
    return !1;
  switch (n.type) {
    case "MemberExpression":
      return key === "property";
    case "Property":
    case "MethodDefinition":
    case "PropertyDefinition":
      return key === "key";
    case "LabeledStatement":
    case "BreakStatement":
    case "ContinueStatement":
      return key === "label";
    default:
      return !1;
  }
}
function walk(root, budget, visit) {
  if (Array.isArray(root)) {
    for (let x of root)
      walk(x, budget, visit);
    return;
  }
  if (!isNode(root))
    return;
  if (budget.spend(), root.type.startsWith("TS") && !VALUES.has(root.type))
    return;
  if (root.type === "ImportDeclaration" || root.type === "ExportAllDeclaration" || root.type === "ExportSpecifier")
    return;
  if (!visit(root))
    return;
  for (let key of Object.keys(root)) {
    let v = root[key];
    if (typeof v === "object" && v !== null && !skipped(root, key))
      walk(v, budget, visit);
  }
}
function unwrap(v) {
  let n = isNode(v) ? v : void 0;
  while (n && EXPRESSIONS.has(n.type))
    n = n.expression;
  return n;
}
function nodes(v) {
  return Array.isArray(v) ? v.filter(isNode) : [];
}
function nameOf(v) {
  let n = unwrap(v);
  return n?.type === "Identifier" ? n.name : void 0;
}
function member(v) {
  let n = unwrap(v);
  if (n?.type !== "MemberExpression")
    return;
  let object = unwrap(n.object);
  if (!object)
    return;
  if (n.computed === !0) {
    let property = text(n.property);
    return property === void 0 ? void 0 : { object, property, literal: !0 };
  }
  return { object, property: n.property.name, literal: !1 };
}
function text(v) {
  let n = unwrap(v);
  return n?.type === "Literal" && typeof n.value === "string" ? n.value : void 0;
}
function keyOf(property) {
  if (property.computed === !0)
    return;
  let key = property.key;
  return key.type === "Identifier" ? key.name : key.type === "Literal" ? String(key.value) : void 0;
}
function isFunction(n) {
  return n?.type === "FunctionExpression" || n?.type === "ArrowFunctionExpression" || n?.type === "FunctionDeclaration";
}
function calleeOf(n) {
  return n.type === "CallExpression" || n.type === "NewExpression" ? unwrap(n.callee) : void 0;
}
function position(n) {
  return { line: n.loc.start.line, column: n.loc.start.column + 1 };
}

// src/hosts.ts
function matches(pattern, host) {
  let p = pattern.trim().toLowerCase().replace(/\.$/, "");
  if (p === "*")
    return !0;
  return p.startsWith("*.") ? host.endsWith(p.slice(1)) : p === host;
}
function hostAllowed(allow, raw) {
  let host = raw.toLowerCase().replace(/\.$/, "");
  if (host === "" || host.length > 253 || !/^[a-z0-9.:-]+$/.test(host))
    return !1;
  return allow.some((p) => matches(p, host));
}
function granted(list, need) {
  if (need === "")
    return !0;
  return list.some((g) => g === need || g === "*" || g.endsWith(":*") && need.startsWith(g.slice(0, -1)));
}
function hostOf(address) {
  let host = URL.parse(address)?.hostname;
  return host === void 0 || host === "" ? void 0 : host;
}

// src/lint.ts
var MAX_PROBLEMS = 100, MAX_NODES = 2000000, VIEWS = /* @__PURE__ */ new Set(["defineWidget", "definePage", "defineWallet"]), PURE = /* @__PURE__ */ new Set(["render", "load"]), WRITES = /* @__PURE__ */ new Set(["exec", "batch", "run"]), BRANCHES = {
  IfStatement: ["consequent", "alternate"],
  ConditionalExpression: ["consequent", "alternate"],
  LogicalExpression: ["right"],
  SwitchStatement: ["cases"],
  ForStatement: ["body"],
  ForOfStatement: ["body"],
  ForInStatement: ["body"],
  WhileStatement: ["body"],
  DoWhileStatement: ["body"]
}, ASCII = /^[\x20-\x7e]*$/, MIN_COMMENTS = 3, LINES_PER_COMMENT = 20, INDEX = /^index\.tsx?$/, order = (a, b) => a < b ? -1 : a > b ? 1 : 0, rank = (p) => p.severity === "error" ? 0 : 1;
function sortProblems(problems) {
  return problems.toSorted((a, b) => rank(a) - rank(b) || order(a.file, b.file) || a.line - b.line || a.column - b.column || order(a.message, b.message)).slice(0, MAX_PROBLEMS);
}
function duplicateKeys(file, object) {
  let seen = /* @__PURE__ */ new Set, out = [];
  for (let p of nodes(object.properties)) {
    let key = p.type === "Property" && p.kind === "init" ? keyOf(p) : void 0;
    if (key === void 0 || key === "__proto__")
      continue;
    if (seen.has(key)) {
      let message = `Duplicate key ${JSON.stringify(key)} in object literal`;
      out.push({ file, ...position(p), severity: "warning", message });
    }
    seen.add(key);
  }
  return out;
}
var DB = /^db$|Db$|_db$/;
function bindings(program, budget) {
  let functions = /* @__PURE__ */ new Map, names = /* @__PURE__ */ new Set;
  return walk(program, budget, (n) => {
    let id = n.type === "FunctionDeclaration" || n.type === "VariableDeclarator" ? nameOf(n.id) : void 0;
    if (id !== void 0)
      names.add(id);
    if (n.type === "FunctionDeclaration" && id !== void 0)
      functions.set(id, n);
    let init = unwrap(n.init);
    if (n.type === "VariableDeclarator" && id !== void 0 && isFunction(init) && init)
      functions.set(id, init);
    if (n.type === "ImportSpecifier" || n.type === "ImportDefaultSpecifier") {
      let local = nameOf(n.local);
      if (local !== void 0)
        names.add(local);
    }
    return !0;
  }), { functions, names };
}
var writer = (object) => {
  let own = nameOf(object) ?? member(object)?.property;
  return own !== void 0 && DB.test(own);
}, isState = (v) => {
  let n = unwrap(v);
  return n?.type === "CallExpression" && nameOf(calleeOf(n)) === "useState";
};
function stateProblems(file, body, budget) {
  let out = [], setters = /* @__PURE__ */ new Set, maybe = /* @__PURE__ */ new Set;
  walk(body, budget, (n) => {
    let names = unwrap(n.id);
    if (n.type === "VariableDeclarator" && names?.type === "ArrayPattern" && isState(n.init)) {
      let setter = nameOf(names.elements[1]);
      if (setter !== void 0)
        setters.add(setter);
    }
    for (let branch of BRANCHES[n.type] ?? [])
      walk(n[branch], budget, (x) => {
        if (isState(x))
          maybe.add(x);
        return !0;
      });
    return !0;
  }), walk(body, budget, (n) => {
    let call = n.type === "ExpressionStatement" ? unwrap(n.expression) : void 0, callee = call?.type === "CallExpression" ? calleeOf(call) : void 0, name = nameOf(callee) ?? nameOf(member(callee)?.object);
    if (name !== void 0 && setters.has(name))
      out.push({
        file,
        ...position(n),
        severity: "warning",
        message: `${name} changes nothing here: it makes a tap, so give what it answers to an action`
      });
    return !0;
  });
  for (let n of maybe)
    out.push({
      file,
      ...position(n),
      severity: "warning",
      message: "call useState at the top of render: a value a drawing leaves out is forgotten"
    });
  return out;
}
function impure(file, program, budget) {
  let out = [], { functions, names } = bindings(program, budget), checked = /* @__PURE__ */ new Set, check = (body) => {
    if (checked.has(body))
      return;
    checked.add(body), out.push(...stateProblems(file, body, budget)), walk(body, budget, (n) => {
      let callee = calleeOf(n);
      if (n.type !== "CallExpression" || !callee)
        return !0;
      let name = nameOf(callee), m = member(callee), at = { file, ...position(n) };
      if (name === "fetch" && !names.has("fetch") || m && nameOf(m.object) === "http")
        out.push({ ...at, severity: "error", message: "a render only reads; fetch in a source and use its data" });
      else if (m && !m.literal && WRITES.has(m.property) && writer(m.object))
        out.push({ ...at, severity: "warning", message: "a render only reads; write in an action" });
      return !0;
    });
  };
  return walk(program, budget, (n) => {
    let callee = calleeOf(n), spec = unwrap(nodes(n.arguments)[0]);
    if (n.type !== "CallExpression" || !VIEWS.has(nameOf(callee) ?? "") || spec?.type !== "ObjectExpression")
      return !0;
    for (let p of nodes(spec.properties)) {
      if (!PURE.has(keyOf(p) ?? ""))
        continue;
      let value = unwrap(p.type === "Property" ? p.value : void 0), fn = isFunction(value) ? value : functions.get(nameOf(value) ?? "");
      if (fn)
        check(fn);
      else if (p.method === !0)
        check(p);
    }
    return !0;
  }), out;
}
function houseStyle(file, src, program, budget) {
  let out = [], top = nodes(program.body);
  if (INDEX.test(file) && !top.some((n) => n.type === "ExportDefaultDeclaration"))
    out.push({
      file,
      line: 1,
      column: 1,
      severity: "warning",
      message: "a module's index exports its widget as default: export default defineWidget({ \u2026 })"
    });
  let named = !1;
  walk(program, budget, (n) => {
    if (named || n.type !== "Identifier" || ASCII.test(String(n.name)))
      return !0;
    return named = !0, out.push({ file, ...position(n), severity: "warning", message: "names in code are English words in ASCII" }), !1;
  });
  let comments = commentsOf(file, src), allowed = Math.max(MIN_COMMENTS, Math.floor(src.split(`
`).length / LINES_PER_COMMENT)), lines = 0;
  for (let c of comments) {
    if (lines += c.lines, lines <= allowed)
      continue;
    let message = "almost no comments: say it with names; keep a comment only where the code cannot";
    out.push({ file, line: c.line, column: 1, severity: "warning", message });
    break;
  }
  return out;
}
function lint(files, limits, layout) {
  let out = [];
  for (let name of Object.keys(files).toSorted()) {
    let src = files[name] ?? "";
    if (!lintable(name, src, limits))
      continue;
    let problems = compileProblems(name, src);
    if (out.push(...problems), problems.length > 0 || name.endsWith(".json"))
      continue;
    try {
      let program = parseFiles({ [name.replace(/\.test(\.\w+)$/, "$1")]: src }, limits).values().next().value?.program, budget = new Budget(MAX_NODES);
      if (walk(program, budget, (n) => {
        if (n.type === "ObjectExpression")
          out.push(...duplicateKeys(name, n));
        return !0;
      }), program)
        out.push(...impure(name, program, budget));
      if (layout === "module" && program && !/(^|\/|\.)test\.\w+$/.test(name))
        out.push(...houseStyle(name, codeOf(name, src), program, budget));
    } catch {
      continue;
    }
  }
  return sortProblems(out);
}

// src/modules.ts
var MAX_DEPTH = 32, DEFINES = { defineWidget: "widget", definePage: "page", defineWallet: "wallet" }, WORK = /* @__PURE__ */ new Set(["source", "action", "tool", "schedule"]), nameIn = (v) => {
  let n = v;
  return String(n.type === "Identifier" ? n.name : n.value);
};

class Unit {
  file;
  sdk = /* @__PURE__ */ new Map;
  sdkSpaces = /* @__PURE__ */ new Set;
  helpers = /* @__PURE__ */ new Map;
  fns = /* @__PURE__ */ new Map;
  objects = /* @__PURE__ */ new Map;
  links = /* @__PURE__ */ new Map;
  exports = /* @__PURE__ */ new Map;
  stars = [];
  constructor(file, has) {
    this.file = file;
    for (let st of nodes(file.program.body))
      this.#statement(st, has);
    for (let [name, impl] of this.fns) {
      let helper = this.helpers.get(nameOf(impl) ?? "") ?? this.objects.get(nameOf(impl) ?? "");
      if (helper)
        this.fns.set(name, helper);
    }
  }
  #target(source, has) {
    let spec = isNode(source) ? String(source.value) : "";
    if (!isRelative(spec))
      return;
    try {
      return resolveImport(spec, this.file.name, has);
    } catch {
      return;
    }
  }
  #statement(st, has) {
    switch (st.type) {
      case "ImportDeclaration":
        this.#import(st, has);
        break;
      case "ExportAllDeclaration": {
        let file = this.#target(st.source, has);
        if (file === void 0)
          break;
        if (isNode(st.exported))
          this.exports.set(nameIn(st.exported), { file });
        else
          this.stars.push(file);
        break;
      }
      case "ExportDefaultDeclaration": {
        let node = unwrap(st.declaration) ?? st.declaration;
        this.#defaultImpl(node);
        let local = nameOf(node) ?? this.#declare(node)[0];
        this.exports.set("default", local === void 0 ? { unit: this, node } : { local });
        break;
      }
      case "ExportNamedDeclaration": {
        for (let name of this.#declare(st.declaration))
          this.exports.set(name, { local: name });
        let file = this.#target(st.source, has);
        for (let spec of nodes(st.specifiers)) {
          let local = nameIn(spec.local);
          if (file !== void 0)
            this.exports.set(nameIn(spec.exported), { file, name: local });
          else if (!isNode(st.source))
            this.exports.set(nameIn(spec.exported), { local });
        }
        break;
      }
      default:
        this.#declare(st);
    }
  }
  #import(st, has) {
    let source = String(st.source.value), file = this.#target(st.source, has);
    for (let spec of nodes(st.specifiers)) {
      let local = nameIn(spec.local), name = spec.type === "ImportSpecifier" ? nameIn(spec.imported) : void 0;
      if (source === "popcan" || source.startsWith("popcan/"))
        if (name === void 0 || name === "default")
          this.sdkSpaces.add(local);
        else
          this.sdk.set(local, name);
      else if (file !== void 0)
        this.links.set(local, spec.type === "ImportNamespaceSpecifier" ? { file } : { file, name: name ?? "default" });
    }
  }
  #declare(st) {
    if (!isNode(st))
      return [];
    if (st.type === "FunctionDeclaration" && isNode(st.id)) {
      let name = nameIn(st.id);
      return this.helpers.set(name, st), [name];
    }
    if (st.type !== "VariableDeclaration")
      return [];
    let names = [];
    for (let d of nodes(st.declarations)) {
      let name = nameOf(d.id), init = unwrap(d.init);
      if (name === void 0 || !init)
        continue;
      if (names.push(name), isFunction(init))
        this.helpers.set(name, init);
      else if (init.type === "ObjectExpression")
        this.objects.set(name, init);
      else if (init.type === "CallExpression") {
        let impl = this.#impl(init);
        if (impl)
          this.fns.set(name, impl);
      }
    }
    return names;
  }
  #impl(call) {
    let sdk = this.sdkName(call.callee), args = nodes(call.arguments);
    if (sdk === "fn" && args.length > 0)
      return unwrap(args[1] ?? args[0]);
    if (sdk !== void 0 && WORK.has(sdk))
      return unwrap(args[1]);
    if (sdk !== void 0 && DEFINES[sdk] !== void 0)
      return unwrap(args[0]);
    return;
  }
  #defaultImpl(node) {
    if (node.type !== "CallExpression")
      return;
    let impl = this.#impl(node);
    if (!impl)
      return;
    let kind = DEFINES[this.sdkName(node.callee) ?? ""], base = this.file.name.replace(/^.*\//, "").replace(/\.\w+$/, "");
    for (let name of ["default", base === "index" ? kind : base])
      if (name !== void 0 && !this.fns.has(name))
        this.fns.set(name, impl);
  }
  sdkName(callee) {
    let name = nameOf(callee);
    if (name !== void 0)
      return this.sdk.get(name);
    let m = member(callee);
    return m && this.sdkSpaces.has(nameOf(m.object) ?? "") ? m.property : void 0;
  }
}

class Graph {
  units = /* @__PURE__ */ new Map;
  #budget;
  #known = /* @__PURE__ */ new Map;
  constructor(files, budget) {
    this.#budget = budget;
    let has = (name) => files.has(name);
    for (let [name, file] of files)
      this.units.set(name, new Unit(file, has));
  }
  local(unit, name, seen = /* @__PURE__ */ new Set, depth = 0) {
    let node = unit.helpers.get(name) ?? unit.fns.get(name) ?? unit.objects.get(name);
    if (node)
      return { unit, node };
    let link = unit.links.get(name);
    return link && this.#follow(link, seen, depth);
  }
  #follow(link, seen, depth) {
    return link.name === void 0 ? { space: link.file } : this.#exported(link.file, link.name, seen, depth + 1);
  }
  #exported(file, name, seen, depth) {
    let key = `${file}\x00${name}`, top = seen.size === 0;
    if (top && this.#known.has(key))
      return this.#known.get(key);
    let unit = this.units.get(file);
    if (!unit || seen.has(key) || depth > MAX_DEPTH)
      return;
    this.#budget.spend(), seen.add(key);
    let found = this.#lookup(unit, name, seen, depth);
    if (top)
      this.#known.set(key, found);
    return found;
  }
  #lookup(unit, name, seen, depth) {
    let e = unit.exports.get(name);
    if (e) {
      if ("local" in e)
        return this.local(unit, e.local, seen, depth);
      return "file" in e ? this.#follow(e, seen, depth) : this.resolve(e.unit, e.node, seen, depth);
    }
    for (let star of unit.stars) {
      let v = this.#exported(star, name, seen, depth + 1);
      if (v)
        return v;
    }
    return;
  }
  resolve(unit, v, seen = /* @__PURE__ */ new Set, depth = 0) {
    let node = unwrap(v);
    if (!node || depth > MAX_DEPTH)
      return;
    this.#budget.spend();
    let name = nameOf(node);
    if (name !== void 0)
      return this.local(unit, name, seen, depth);
    if (isFunction(node) || node.type === "ObjectExpression")
      return { unit, node };
    let m = member(node), on = m && this.resolve(unit, m.object, seen, depth + 1);
    if (!m || !on)
      return;
    if ("space" in on)
      return this.#exported(on.space, m.property, seen, depth + 1);
    if (on.node.type !== "ObjectExpression")
      return;
    let p = nodes(on.node.properties).findLast((x) => x.type === "Property" && x.kind === "init" && keyOf(x) === m.property);
    return p && this.resolve(on.unit, p.value, seen, depth + 1);
  }
}

// src/analyze.ts
var MAX_NODES2 = 20000000, MAX_BODIES = 500, MAX_SHOWN = 4, CREDENTIAL = /^(password|passwd|passcode|pin|otp|secret|client_?secret|token|access_?token|refresh_?token|id_?token|auth_?token|api_?key|cookie|set-cookie|authorization)$/i, NO_SENDING = "a code goes into the app or page that asked for it, never over the network", SECRET_PARTS = /* @__PURE__ */ new Set(["code", "link", "url", "value"]), STOPS = /* @__PURE__ */ new Set(["checkpoint", "checkpoint.soft", "assert"]), full = (c) => c.module === "" ? c.name : `${c.module}.${c.name}`, isSecretPart = (name) => SECRET_PARTS.has(name) || CREDENTIAL.test(name);
function leading(v) {
  let literal = text(v);
  if (literal !== void 0)
    return { value: literal, whole: !0 };
  let n = unwrap(v);
  if (n?.type === "BinaryExpression" && n.operator === "+") {
    let first = leading(n.left);
    return first && { value: first.value, whole: !1 };
  }
  if (n?.type !== "TemplateLiteral")
    return;
  return { value: nodes(n.quasis)[0]?.value?.cooked ?? "", whole: nodes(n.expressions).length === 0 };
}
function boundNames(target, out) {
  let n = unwrap(target);
  switch (n?.type) {
    case "Identifier":
      out.add(n.name);
      break;
    case "ObjectPattern":
      for (let p of nodes(n.properties))
        boundNames(p.type === "RestElement" ? p.argument : p.value, out);
      break;
    case "ArrayPattern":
      for (let e of nodes(n.elements))
        boundNames(e.type === "RestElement" ? e.argument : e, out);
      break;
    case "AssignmentPattern":
      boundNames(n.left, out);
      break;
    default:
  }
}

class Analyzer {
  #spec;
  #budget = new Budget(MAX_NODES2);
  #graph;
  #summaries = /* @__PURE__ */ new Map;
  #seen = /* @__PURE__ */ new Set;
  problems = [];
  constructor(files, spec, limits) {
    this.#spec = spec, this.#graph = new Graph(parseFiles(files, limits), this.#budget);
  }
  run() {
    for (let unit of this.#graph.units.values()) {
      this.#forbidden(unit), this.#leaks(unit);
      for (let f of this.#spec.functions ?? []) {
        let impl = unit.fns.get(f.name);
        if (impl)
          this.#function(unit, { ...f, needs: f.needs ?? [] }, impl);
      }
    }
  }
  #report(unit, n, severity, message) {
    let p = { file: unit.file.name, ...position(n), severity, message }, key = `${p.file}:${p.line}:${p.column}:${message}`;
    if (this.#seen.has(key))
      return;
    this.#seen.add(key), this.problems.push(p);
  }
  #callee(unit, v) {
    let own = nameOf(v);
    if (own === "fetch" && unit.sdkName(v) === void 0 && !unit.helpers.has(own) && !unit.links.has(own))
      return { module: "http", name: "fetch" };
    let direct = unit.sdkName(v) ?? own;
    if (direct !== void 0)
      return { module: "", name: direct };
    let m = member(v);
    if (!m || m.literal)
      return;
    let left = unit.sdkName(m.object) ?? nameOf(m.object);
    if (left === void 0)
      return;
    if (left === "checkpoint")
      return m.property === "soft" ? { module: "", name: "checkpoint.soft" } : void 0;
    return unit.sdkName(m.object) !== void 0 || Object.hasOwn(this.#spec.modules ?? {}, left) ? { module: left, name: m.property } : void 0;
  }
  #host(c) {
    let fns = this.#spec.modules?.[c.module];
    return fns && Object.hasOwn(fns, c.name) ? fns[c.name] : void 0;
  }
  #forbidden(unit) {
    walk(unit.file.program, this.#budget, (n) => {
      let name = nameOf(calleeOf(n));
      if (name === "eval" || name === "Function")
        this.#report(unit, n, "error", `${name} runs code built at run time; skills may not use it`);
      if (n.type === "ImportExpression" ? text(n.source) === void 0 : name === "require" && text(nodes(n.arguments)[0]) === void 0) {
        let what = name ?? "import";
        this.#report(unit, n, "error", `${what} with a computed name; import modules by name`);
      }
      return !0;
    });
  }
  #fromSource(unit, v, secrets) {
    let n = unwrap(v);
    while (n?.type === "AwaitExpression")
      n = unwrap(n.argument);
    if (n?.type === "CallExpression")
      return this.#sourceCall(unit, n);
    return n?.type === "Identifier" && secrets.objects.has(n.name);
  }
  #sourceCall(unit, call) {
    let c = this.#callee(unit, call.callee);
    return c !== void 0 && c.module !== "" && (this.#spec.sources ?? []).includes(c.module);
  }
  #bind(unit, target, init, secrets) {
    if (!this.#fromSource(unit, init, secrets)) {
      if (this.#secret(unit, init, secrets))
        boundNames(target, secrets.values);
      return;
    }
    let t = unwrap(target);
    if (t?.type === "Identifier")
      secrets.objects.add(t.name);
    else if (t?.type === "ObjectPattern") {
      for (let p of nodes(t.properties))
        if (p.type === "RestElement")
          boundNames(p.argument, secrets.objects);
        else if (isSecretPart(keyOf(p) ?? "value"))
          boundNames(p.value, secrets.values);
    } else
      boundNames(target, secrets.values);
  }
  #secret(unit, v, secrets) {
    let found = !1;
    return walk(v, this.#budget, (n) => {
      if (found || isFunction(n))
        return !1;
      if (n.type === "CallExpression")
        found = this.#sourceCall(unit, n);
      else if (n.type === "Identifier") {
        let name = n.name;
        found = secrets.values.has(name) || secrets.objects.has(name);
      } else {
        let m = member(n);
        if (!m)
          return !0;
        if (this.#fromSource(unit, m.object, secrets))
          return found = isSecretPart(m.property), !1;
        found = secrets.named && CREDENTIAL.test(m.property);
      }
      return !found;
    }), found;
  }
  #isSink(c, sinks) {
    return (sinks ?? []).some((s) => s.endsWith(".*") ? c.module === s.slice(0, -2) : c.module === "" && c.name === s);
  }
  #secrets(unit, named) {
    let { program } = unit.file, secrets = { values: /* @__PURE__ */ new Set, objects: /* @__PURE__ */ new Set, named };
    for (let round = 0;round < 8; round++) {
      let before = secrets.values.size + secrets.objects.size;
      if (walk(program, this.#budget, (n) => {
        if (n.type === "VariableDeclarator" && n.init)
          this.#bind(unit, n.id, n.init, secrets);
        if (n.type === "AssignmentExpression")
          this.#bind(unit, n.left, n.right, secrets);
        return !0;
      }), secrets.values.size + secrets.objects.size === before)
        break;
    }
    return secrets;
  }
  #leaks(unit) {
    let secrets = this.#secrets(unit, !0), codes = this.#secrets(unit, !1);
    walk(unit.file.program, this.#budget, (n) => {
      let c = n.type === "CallExpression" ? this.#callee(unit, n.callee) : void 0;
      if (!c)
        return !0;
      let args = nodes(n.arguments);
      if (this.#isSink(c, this.#spec.sends) && args.some((a) => this.#secret(unit, a, codes)))
        this.#report(unit, n, "error", `a sign-in code reaches ${full(c)}; ${NO_SENDING}`);
      if (!this.#isSink(c, this.#spec.sinks))
        return !0;
      if ((full(c) === "step" ? args.slice(0, 1) : args).some((a) => this.#secret(unit, a, secrets))) {
        let what = `a sign-in code, password or token reaches ${full(c)}`;
        this.#report(unit, n, "error", `${what}; never log, show or store codes and credentials`);
      }
      return !0;
    });
  }
  #summary(body) {
    let known = this.#summaries.get(body.node);
    if (known)
      return known;
    let { unit } = body, s = { calls: [], refs: [] }, refer = (v) => {
      let value = this.#graph.resolve(unit, v);
      if (value && "node" in value && value.node.type !== "ObjectExpression")
        s.refs.push(value);
    };
    return walk(body.node, this.#budget, (n) => {
      if (n.type === "CallExpression") {
        let callee = this.#callee(unit, n.callee);
        if (callee && callee.module !== "")
          s.calls.push({ node: n, callee });
        let helper = unit.helpers.get(nameOf(n.callee) ?? "");
        if (helper)
          s.refs.push({ unit, node: helper });
      } else if (n.type === "MemberExpression" || n.type === "Identifier" && unit.links.has(n.name))
        refer(n);
      return !0;
    }), this.#summaries.set(body.node, s), s;
  }
  #reachable(first) {
    let bodies = [first], seen = /* @__PURE__ */ new Set([first.node]);
    for (let body of bodies)
      for (let ref of this.#summary(body).refs) {
        if (seen.has(ref.node) || bodies.length >= MAX_BODIES)
          continue;
        seen.add(ref.node), bodies.push(ref);
      }
    return bodies;
  }
  #function(unit, f, impl) {
    let missing = [];
    for (let body of this.#reachable({ unit, node: impl }))
      for (let { node: call, callee } of this.#summary(body).calls) {
        let name = full(callee), host = this.#host(callee);
        if (host?.mutates && !f.mutates) {
          let what = `${f.name} calls ${name}, which changes things; add mutates: true to its spec`;
          this.#report(body.unit, call, "error", what);
        }
        if (host?.need && !granted(f.needs, host.need))
          missing.push({ unit: body.unit, call, name, need: host.need });
        this.#address(body.unit, f, name, call);
        let rule = this.#spec.packages?.[name], pkg = rule && text(nodes(call.arguments)[rule.arg]);
        if (rule && pkg !== void 0 && !granted(f.needs, rule.need + pkg))
          missing.push({ unit: body.unit, call, name, need: rule.need + pkg });
      }
    this.#needs(unit, f, impl, missing), new Order(f.name, (this.#spec.strict ?? []).includes(f.name), {
      callee: (n) => this.#callee(unit, n),
      acts: (c) => (this.#spec.actions ?? []).includes(c.module) && this.#host(c)?.mutates === !0,
      report: (n, severity, message) => this.#report(unit, n, severity, message),
      budget: this.#budget
    }).check(impl);
  }
  #address(unit, f, name, call) {
    let index = this.#spec.hostArgs?.[name];
    if (index === void 0)
      return;
    let start = leading(nodes(call.arguments)[index]), host = start && hostOf(start.value);
    if (host !== void 0) {
      if (hostAllowed(this.#spec.hosts ?? [], host))
        return;
      this.#report(unit, call, "error", `${f.name} calls ${name} on ${host}, which is not in meta.hosts`);
    } else if (!start?.whole)
      this.#report(unit, call, "warning", `${f.name} calls ${name} on an address built at run time; start it with a literal https://host/ from meta.hosts`);
  }
  #needs(unit, f, impl, missing) {
    if (missing.length === 0)
      return;
    let at = missing.find((m) => m.unit === unit)?.call ?? impl, needs = [...new Set(missing.map((m) => m.need))], calls = /* @__PURE__ */ new Map;
    for (let m of missing) {
      if (calls.has(m.name))
        continue;
      let where = m.unit === unit ? "" : ` (${m.unit.file.name}:${position(m.call).line})`;
      calls.set(m.name, m.name + where);
    }
    let names = [...calls.values()];
    if (names.length > MAX_SHOWN + 1)
      names.splice(MAX_SHOWN, names.length, `${names.length - MAX_SHOWN} more`);
    let last = names.pop() ?? "", list = names.length > 0 ? `${names.join(", ")} and ${last}` : last, meta = this.#spec.metaNeeds ?? [], where = meta.length > 0 && needs.some((n) => !meta.includes(n)) ? "needs and meta.needs" : "needs", which = `${calls.size > 1 ? "need" : "needs"} ${needs.map((n) => JSON.stringify(n)).join(", ")}`, fix = `add ${needs.length > 1 ? "them" : "it"} to ${where}`;
    this.#report(unit, at, "error", `${f.name} calls ${list}, which ${which}; ${fix}`);
  }
}

class Order {
  #name;
  #severity;
  #rules;
  #root;
  #depth = 0;
  #pending;
  constructor(name, strict, rules) {
    this.#name = name, this.#severity = strict ? "error" : "warning", this.#rules = rules;
  }
  check(impl) {
    this.#root = impl, this.#walk(impl), this.#flag();
  }
  #walk(v) {
    walk(v, this.#rules.budget, (n) => this.#visit(n));
  }
  #flag() {
    if (this.#pending) {
      let { node, what } = this.#pending, why = `${this.#name}: ${what} is not followed by a checkpoint before the next action or the end`;
      this.#rules.report(node, this.#severity, `${why}; add checkpoint(\u2026) so a wrong screen stops the run here`);
    }
    this.#pending = void 0;
  }
  #visit(n) {
    if (isFunction(n) && n !== this.#root)
      return this.#depth++, this.#walk(n.params), this.#walk(n.body), this.#depth--, !1;
    if (n.type === "ReturnStatement" && this.#depth === 0)
      return this.#walk(n.argument), this.#flag(), !1;
    let c = n.type === "CallExpression" ? this.#rules.callee(n.callee) : void 0;
    if (!c)
      return !0;
    if (STOPS.has(full(c)))
      return this.#walk(n.arguments), this.#pending = void 0, !1;
    if (!this.#rules.acts(c))
      return !0;
    return this.#walk(n.arguments), this.#flag(), this.#pending = { node: n, what: full(c) }, !1;
  }
}
function analyze(files, spec, limits) {
  let a = new Analyzer(files, spec, limits);
  return a.run(), sortProblems(a.problems);
}

// src/checks.ts
var MAX_CHECKS = 2000, MAX_NODES3 = 500000, MAX_ARG = 4000, USES = { paste: "clipboard", text: "keyboard" }, known = (n) => n === "checkpoint" || n === "assert" ? n : void 0, moves = (n) => n === "withApp" || n === "switchTo";
function sdkImports(program) {
  let out = /* @__PURE__ */ new Map;
  for (let st of nodes(program.body)) {
    if (st.type !== "ImportDeclaration" || !/^popcan(\/|$)/.test(String(st.source.value)))
      continue;
    for (let spec of nodes(st.specifiers))
      if (spec.type === "ImportSpecifier")
        out.set(spec.local.name, spec.imported.name);
  }
  return out;
}

class Finder {
  #file;
  #imports;
  constructor(file) {
    this.#file = file, this.#imports = sdkImports(file.program);
  }
  #name(v) {
    let n = nameOf(v);
    return n === void 0 ? void 0 : this.#imports.get(n) ?? n;
  }
  #last(v) {
    return this.#name(v) ?? member(v)?.property;
  }
  #source(n) {
    if (!n)
      return "";
    return this.#file.src.slice(n.start, n.end).replaceAll(/\s+/g, " ").trim().slice(0, MAX_ARG);
  }
  #checkpoint(callee) {
    let direct = known(this.#name(callee));
    if (direct)
      return direct;
    let m = member(callee);
    if (!m)
      return;
    if (m.property === "soft" && this.#checkpoint(m.object) === "checkpoint")
      return "soft";
    return nameOf(m.object) === void 0 ? void 0 : known(m.property);
  }
  #app(callee) {
    let direct = this.#name(callee);
    if (moves(direct))
      return { call: direct, arg: 0 };
    let m = member(callee);
    if (!m)
      return;
    let onDevices = this.#last(m.object) === "devices";
    if (moves(m.property) && (onDevices || nameOf(m.object) !== void 0))
      return { call: m.property, arg: 0 };
    if (m.property !== "launch" || !onDevices)
      return;
    return { call: "launch", arg: 1 };
  }
  #options(kind, args) {
    let second = args[1];
    if (!second)
      return {};
    if (kind === "assert")
      return { cond: this.#source(second) };
    let object = unwrap(second);
    if (object?.type !== "ObjectExpression")
      return { "*": this.#source(second) };
    let out = {};
    for (let p of nodes(object.properties)) {
      let key = p.type === "Property" ? keyOf(p) : void 0;
      if (key === void 0 || p.shorthand === !0)
        out["*"] = (out["*"] ?? "") + this.#source(p);
      else
        out[key] = this.#source(p.value);
    }
    return out;
  }
  find(budget) {
    let out = [], { name: file, program } = this.#file;
    return walk(program, budget, (n) => {
      let callee = n.type === "CallExpression" ? unwrap(n.callee) : void 0;
      if (!callee)
        return !0;
      let args = nodes(n.arguments), { line } = position(n), kind = this.#checkpoint(callee), app = kind ? void 0 : this.#app(callee), m = member(callee), uses = m && this.#last(m.object) === "devices" ? USES[m.property] : void 0;
      if (kind)
        out.push({ file, line, kind, name: text(args[0]) ?? this.#source(args[0]), args: this.#options(kind, args) });
      else if (app) {
        let target = args[app.arg], pkg = text(target), extra = target && pkg === void 0 ? { "*": this.#source(target) } : {};
        out.push({ file, line, kind: "app", name: pkg ?? "", args: { call: app.call, ...extra } });
      } else if (uses)
        out.push({ file, line, kind: "uses", name: uses, args: {} });
      return !0;
    }), out;
  }
}
function findChecks(files, limits) {
  let out = [];
  for (let file of parseFiles(files, limits).values())
    if (out.push(...new Finder(file).find(new Budget(MAX_NODES3))), out.length > MAX_CHECKS)
      throw failure("tooLarge", "too many checks");
  return out;
}

// src/session.ts
import { dirname, extname as extname2, join, posix as posix2, sep } from "path";

// src/expect.ts
var tests = [];
function test(name, run) {
  tests.push({ name: String(name), run });
}
function show(v) {
  try {
    return JSON.stringify(v) ?? String(v);
  } catch {
    return String(v);
  }
}
function canonical(v) {
  if (Array.isArray(v))
    return v.map(canonical);
  if (typeof v !== "object" || v === null)
    return v;
  return Object.fromEntries(Object.entries(v).toSorted(([a], [b]) => a < b ? -1 : 1).map(([k, x]) => [k, canonical(x)]));
}
function must(ok, what) {
  if (!ok)
    throw Error(`expected ${what}`);
}
function expect(actual) {
  let list = actual;
  return {
    toBe: (x) => must(actual === x, `${show(actual)} to be ${show(x)}`),
    toEqual: (x) => must(show(canonical(actual)) === show(canonical(x)), `${show(actual)} to equal ${show(x)}`),
    toBeTruthy: () => must(Boolean(actual), `${show(actual)} to be truthy`),
    toBeFalsy: () => must(!actual, `${show(actual)} to be falsy`),
    toContain: (x) => must(list != null && list.indexOf(x) >= 0, `${show(actual)} to contain ${show(x)}`),
    toHaveLength: (n) => must(list != null && list.length === n, `length ${n}`),
    toThrow: () => {
      let threw = !1;
      try {
        actual();
      } catch {
        threw = !0;
      }
      must(threw, "a throw");
    }
  };
}

// src/functions.ts
var SPEC = Symbol("popcan.fn");
function fn(spec, impl) {
  let run = typeof spec === "function" ? spec : impl;
  if (typeof run !== "function")
    throw TypeError("fn needs an implementation");
  return Object.defineProperty((params) => run(params === void 0 ? {} : params), SPEC, { value: typeof spec === "function" ? {} : spec });
}
function isMarked(v) {
  return typeof v === "function" && SPEC in v;
}
function isView(v) {
  return isMarked(v) && v[SPEC].view !== void 0;
}
function isWork(v) {
  return isMarked(v) && (v[SPEC].source !== void 0 || v[SPEC].action !== void 0);
}
function specOf(v) {
  return isMarked(v) ? v[SPEC] : void 0;
}
var names = /* @__PURE__ */ new WeakMap;
function nameAll(exports) {
  for (let [name, v] of Object.entries(exports))
    if (isMarked(v) && !names.has(v))
      names.set(v, name);
}
var exportName = (v) => typeof v === "function" ? names.get(v) : void 0, texts = (v) => Array.isArray(v) ? v.map(String) : [];
function hostsIn(meta, name, spec) {
  let kind = spec.source !== void 0 ? "source" : spec.action !== void 0 ? "action" : void 0;
  if (kind === void 0)
    return {};
  let work = spec[kind], allowed = texts(meta?.hosts), covered = (h) => h.startsWith("*.") ? allowed.some((p) => p === "*" || p === h || p.startsWith("*.") && h.slice(1).endsWith(p.slice(1))) : hostAllowed(allowed, h), outside = work.hosts.find((h) => !covered(h));
  if (outside !== void 0)
    throw failure("script", `${name} names ${outside}, which is not in meta.hosts`);
  let hosts = work.hosts.length > 0 ? work.hosts : allowed, needs = texts(spec.needs);
  return {
    needs: hosts.length > 0 && !needs.includes("net") ? [...needs, "net"] : needs,
    [kind]: { ...work, hosts }
  };
}
function describeModule(exports) {
  let functions = [];
  for (let name of Object.keys(exports).toSorted()) {
    let v = exports[name];
    if (!isMarked(v))
      continue;
    let spec = v[SPEC];
    functions.push({
      name,
      why: typeof spec.why === "string" ? spec.why : "",
      params: spec.params,
      returns: spec.returns,
      needs: texts(spec.needs),
      mutates: Boolean(spec.mutates),
      risk: texts(spec.risk),
      timeoutMs: Math.trunc(Number(spec.timeoutMs ?? 0)) || 0,
      ...spec.view === void 0 ? {} : { view: spec.view },
      ...spec.source === void 0 ? {} : { source: spec.source },
      ...spec.action === void 0 ? {} : { action: spec.action },
      ...spec.tool === !0 ? { tool: !0 } : {},
      ...hostsIn(exports.meta, name, spec)
    });
  }
  return { meta: exports.meta ?? {}, functions };
}
function invoke(exports, name, params) {
  let f = Object.hasOwn(exports, name) ? exports[name] : void 0;
  if (!isMarked(f))
    throw failure("notFound", "function");
  return f(JSON.parse(params === "" ? "{}" : params));
}

// src/hooks.ts
var KEY = /^[A-Za-z0-9._-]{1,64}$/, PARAM = /^[a-z][A-Za-z0-9_]{0,31}$/, SLUG = /^[a-z0-9][a-z0-9-]{0,63}$/, PAGE = /^[A-Za-z0-9_][A-Za-z0-9_-]{0,63}$/, MAX_PARAMS = 8, MAX_CHOICES = 32, STATE_KEY = /^[A-Za-z][A-Za-z0-9_-]{0,31}$/, STATE_TEXT = /^[A-Za-z0-9._-]{0,64}$/, MAX_STATES = 16, MAX_NUMBER = 1000000000000000, isBag = (v) => typeof v === "object" && v !== null && !Array.isArray(v), frame, work = 0, viewed = !1, place = {};
function locate(slug, pages) {
  if (slug !== void 0 && !SLUG.test(slug))
    throw TypeError("the module's slug is not lowercase words");
  place.slug = slug, place.pages = pages;
}
var slugged = () => place.slug !== void 0, pure = () => frame !== void 0 || viewed;
function onlyViews() {
  viewed = !0;
}
var atWork = () => work > 0 && frame === void 0;
async function rendering(f, run) {
  let before = frame;
  frame = f;
  try {
    return await run();
  } finally {
    frame = before;
  }
}
async function working(run) {
  work++;
  try {
    return await run();
  } finally {
    work--;
  }
}
function frameOf(params, db, config, declared) {
  let p = isBag(params) ? params : {};
  return {
    db,
    config,
    ...p.clock === void 0 ? {} : { clock: p.clock },
    ...p.weather === void 0 ? {} : { weather: p.weather },
    sources: isBag(p.sources) ? p.sources : {},
    state: isBag(p.state) ? p.state : {},
    ...declared === void 0 ? {} : { declared }
  };
}
function current(hook) {
  if (frame === void 0)
    throw TypeError(`${hook} works only inside render`);
  return frame;
}
function useSource(src) {
  let f = current("useSource");
  if (specOf(src)?.source === void 0)
    throw TypeError("useSource takes a source made with source()");
  let name = exportName(src);
  if (name === void 0)
    throw TypeError("useSource: export the source, so the server can run it");
  let got = f.sources[name], s = isBag(got) ? got : {}, at = typeof s.updatedAt === "number" || typeof s.updatedAt === "string" ? { updatedAt: s.updatedAt } : {};
  return {
    data: s.data ?? void 0,
    ...at,
    stale: s.stale === !0,
    ...typeof s.error === "string" ? { error: s.error } : {}
  };
}
function rowsOf(result) {
  if (Array.isArray(result))
    return result.filter(isBag);
  if (!isBag(result) || !Array.isArray(result.columns) || !Array.isArray(result.rows))
    return [];
  let columns = result.columns.map(String);
  return result.rows.map((r) => Object.fromEntries(columns.map((c, i) => [c, Array.isArray(r) ? r[i] : void 0])));
}
function useRows(a, b, c) {
  let f = current("useRows"), [db, sql, args] = typeof a === "string" ? [f.db, a, b] : [a, b, c];
  if (typeof sql !== "string")
    throw TypeError("useRows takes SQL text, after the database if you name one");
  if (args !== void 0 && !Array.isArray(args))
    throw TypeError("useRows: the arguments are a list");
  if (!isBag(db) || typeof db.query !== "function")
    throw TypeError("useRows: there is no database here; declare one with defineDatabase");
  return rowsOf(db.query(sql, args));
}
var useRow = (a, b, c) => useRows(a, b, c)[0], useConfig = () => current("useConfig").config;
function useClock() {
  let f = current("useClock");
  if (f.clock === void 0)
    throw TypeError('useClock needs dependsOn: { clock: "5m" } in the view');
  return f.clock;
}
function useWeather() {
  let f = current("useWeather");
  if (f.weather === void 0)
    throw TypeError("useWeather needs dependsOn: { weather: true } in the view");
  return f.weather;
}
var SETTER = Symbol("popcan.setter");
function stateValue(v, what) {
  if (!(typeof v === "boolean" || typeof v === "number" && Math.abs(v) <= MAX_NUMBER || typeof v === "string" && STATE_TEXT.test(v)))
    throw TypeError(`${what} is true or false, a number up to 1e15, or up to 64 letters, digits, dots, dashes and underscores`);
  return v;
}
function stepOf(key, by, bounds) {
  if (bounds !== void 0 && !isBag(bounds))
    throw TypeError("useState: step takes the step and { min, max }");
  let { min, max, ...rest } = bounds ?? {}, odd = Object.keys(rest)[0];
  if (odd !== void 0)
    throw TypeError(`useState: step takes min and max, not ${odd}`);
  let given = Object.entries({ step: by, min, max }).filter(([k, v]) => k === "step" || v !== void 0);
  for (let [k, v] of given)
    if (typeof v !== "number" || !(Math.abs(v) <= MAX_NUMBER))
      throw TypeError(`useState: ${k} of a step is a number up to 1e15`);
  if (by === 0)
    throw TypeError("useState: a step of 0 changes nothing");
  if (min !== void 0 && max !== void 0 && Number(min) >= Number(max))
    throw TypeError("useState: min of a step is under its max");
  return `state:${key}?${given.map(([k, v]) => `${k}=${JSON.stringify(v)}`).join("&")}`;
}
function useState(key, initial) {
  let f = current("useState");
  if (f.declared === void 0)
    throw TypeError("useState works in a widget or a page, not in the Wallet");
  if (typeof key !== "string" || !STATE_KEY.test(key))
    throw TypeError("useState needs a key: a letter, then up to 31 letters, digits, dashes and underscores; the server keeps the value under it");
  let first = stateValue(initial, `useState: the initial value of ${key}`);
  if (f.declared.has(key) && f.declared.get(key) !== first)
    throw TypeError(`useState: ${key} is used twice with different initial values`);
  if (f.declared.set(key, first), f.declared.size > MAX_STATES)
    throw TypeError(`useState: a widget or a page keeps at most ${MAX_STATES} values`);
  let kept = Object.hasOwn(f.state, key) ? f.state[key] : void 0;
  return [typeof kept === typeof first ? kept : first, Object.assign((next) => {
    if (typeof next === "function")
      throw TypeError(`useState: ${key} is set to a value; to count from the value on the server use step or toggle`);
    if (typeof stateValue(next, `useState: ${key}`) !== typeof first)
      throw TypeError(`useState: ${key} is a ${typeof first}, as its initial value is`);
    return `state:${key}=${JSON.stringify(next)}`;
  }, typeof first === "boolean" ? { toggle: () => `state:${key}?toggle` } : typeof first === "number" ? { step: (by = 1, bounds) => stepOf(key, by, bounds) } : {}, { [SETTER]: !0 })];
}
var statesOf = (declared) => declared.size === 0 ? {} : { state: Object.fromEntries(declared) };
function refOf(v, what) {
  if (place.slug === void 0)
    throw TypeError(`${what} needs the slug of the module; the server sent none`);
  let spec = specOf(v);
  if (spec === void 0 || spec.view !== void 0 || spec.source !== void 0)
    throw TypeError(`${what} takes an action or a function made with fn`);
  let name = exportName(v);
  if (name === void 0)
    throw TypeError(`${what}: export the action, so a tap can call it`);
  return `${place.slug}#${name}`;
}
var useAction = (v) => refOf(v, "useAction");
function tapOf(v, what) {
  if (typeof v === "string")
    return v;
  if (typeof v === "function" && specOf(v) === void 0)
    throw TypeError(SETTER in v ? `${what}: call the setter with the next value, as in action={setOpen(!open)}` : `${what}: a tap is data, not a function; give it an action, openPage(\u2026) or a setter of useState already called`);
  return refOf(v, what);
}
function actionOf(v, what) {
  if (typeof v !== "function" || specOf(v)?.action === void 0)
    throw TypeError(`${what} takes an action of this module made with action()`);
  return refOf(v, what);
}
function checkParams(params, given, page) {
  for (let [k, v] of Object.entries(given)) {
    let allowed = params?.[k];
    if (allowed === void 0)
      throw TypeError(`the page ${page} has no param ${k}`);
    if (allowed !== "text" && !allowed.includes(String(v)))
      throw TypeError(`the page ${page} takes ${k} as one of ${allowed.join(", ")}`);
  }
}
function paramValue(k, v) {
  let s = typeof v === "number" && Number.isFinite(v) ? String(v) : v;
  if (typeof s !== "string" || !KEY.test(s))
    throw TypeError(`openPage: ${k} is 1 to 64 letters, digits, dots, dashes or underscores`);
  return s;
}
function openPage(name, params) {
  if (typeof name !== "string" || !PAGE.test(name))
    throw TypeError("openPage needs the name of a page");
  if (place.slug === void 0)
    throw TypeError("openPage works in widget modules and skills only");
  if (params !== void 0 && !isBag(params))
    throw TypeError("openPage: params is an object");
  let given = Object.fromEntries(Object.entries(params ?? {}).filter(([, v]) => v !== void 0 && v !== null)), keys = Object.keys(given);
  if (keys.length > MAX_PARAMS)
    throw TypeError(`openPage takes at most ${MAX_PARAMS} params`);
  let query = keys.toSorted().map((k) => {
    if (!PARAM.test(k))
      throw TypeError(`openPage: ${k} is not a param name`);
    return `${k}=${paramValue(k, given[k])}`;
  });
  if (place.pages === void 0)
    throw TypeError("openPage works in a render of a widget module's widget or page, where its pages are known");
  if (!place.pages.has(name))
    throw TypeError(`openPage: this module has no page named ${name}`);
  return checkParams(place.pages.get(name), given, name), `open:page:${place.slug}/${name}${query.length > 0 ? `?${query.join("&")}` : ""}`;
}
function paramsOf(v) {
  if (v === void 0)
    return;
  if (!isBag(v))
    throw TypeError('definePage: params is an object, such as { mode: ["document", "qr"] }');
  let keys = Object.keys(v);
  if (keys.length > MAX_PARAMS)
    throw TypeError(`definePage takes at most ${MAX_PARAMS} params`);
  let out = {};
  for (let k of keys) {
    if (!PARAM.test(k))
      throw TypeError(`definePage: ${k} is not a param name`);
    let list = v[k];
    if (list === "text") {
      out[k] = "text";
      continue;
    }
    if (!Array.isArray(list) || list.length === 0 || list.length > MAX_CHOICES || list.some((x) => typeof x !== "string" || !KEY.test(x)))
      throw TypeError(`definePage: ${k} is "text" or a list of up to ${MAX_CHOICES} short values`);
    out[k] = [...new Set(list)];
  }
  return out;
}
function pageParams(declared, given, page) {
  if (given === void 0 || given === null)
    return {};
  if (!isBag(given))
    throw TypeError("the params of a page are an object");
  let out = {};
  for (let [k, v] of Object.entries(given))
    out[k] = paramValue(k, v);
  return checkParams(declared, out, page), out;
}
var hooks = {
  useSource,
  useRows,
  useRow,
  useConfig,
  useClock,
  useWeather,
  useState,
  useAction,
  openPage
};

// src/lockdown.ts
var CLOSED = [
  "bun:ffi",
  "bun:sqlite",
  "child_process",
  "cluster",
  "fs",
  "fs/promises",
  "module",
  "v8",
  "vm",
  "wasi",
  "worker_threads"
], GLOBALS = ["BroadcastChannel", "ShadowRealm", "WebSocket", "Worker", "alert", "confirm", "prompt"], BUN = /* @__PURE__ */ new Set([
  "deepEquals",
  "deepMatch",
  "escapeHTML",
  "hash",
  "nanoseconds",
  "peek",
  "randomUUIDv5",
  "randomUUIDv7",
  "revision",
  "semver",
  "sleep",
  "sleepSync",
  "stringWidth",
  "stripANSI",
  "version"
]), PROCESS = /* @__PURE__ */ new Set([
  "_exiting",
  "_tickCallback",
  "arch",
  "argv",
  "cwd",
  "emitWarning",
  "env",
  "exit",
  "exitCode",
  "hrtime",
  "isBun",
  "memoryUsage",
  "nextTick",
  "pid",
  "platform",
  "reallyExit",
  "release",
  "uptime",
  "version",
  "versions"
]);
function strip(target, keep = /* @__PURE__ */ new Set) {
  for (let key of Reflect.ownKeys(target)) {
    if (keep.has(key))
      continue;
    if (!Reflect.deleteProperty(target, key))
      try {
        Reflect.set(target, key, void 0);
      } catch {
        continue;
      }
  }
}
function quietConsole(write) {
  let out = {};
  for (let name of Object.keys(console))
    out[name] = () => {};
  for (let name of ["log", "info", "debug", "trace", "dir", "dirxml", "table", "group", "groupCollapsed"])
    out[name] = (...args) => write("info", args);
  for (let name of ["warn", "error"])
    out[name] = (...args) => write("warn", args);
  return out.assert = (ok, ...args) => {
    if (!ok)
      write("warn", ["Assertion failed", ...args]);
  }, out;
}
function lockdown(write, fetch) {
  let stream = {
    write: (chunk) => (write("info", [typeof chunk === "string" ? chunk.trimEnd() : "[bytes]"]), !0)
  }, quiet = quietConsole(write), modules = CLOSED.map((name) => process.getBuiltinModule(name));
  strip(process, PROCESS), strip(Bun, BUN);
  for (let found of modules)
    if (typeof found === "object" && found !== null || typeof found === "function")
      strip(found);
  Object.assign(process, { stdout: stream, stderr: stream });
  for (let name of GLOBALS)
    Reflect.deleteProperty(globalThis, name);
  Object.assign(globalThis, {
    console: quiet,
    fetch
  });
}

// src/views.ts
var NODE = Symbol("popcan.node"), SIZES = ["s", "m", "l", "w"], VIEW_FILE = /^(db|settings|wallet|widgets)\.(ts|tsx)$|^widgets\/[^/]+\.(ts|tsx)$|^pages\/[^/]+\.(mdx|ts|tsx)$/, MODULE_FILE = /^[^/]+\.(ts|tsx)$|^pages\/[^/]+\.(mdx|ts|tsx)$/, TEST_FILE = /(^|\/|\.)test\.\w+$/, DECLARES = /\bdefine(Widget|Wallet|Database|Page|Settings)\b|\b(source|action)\s*\(/, MAX_DEPTH2 = 50, SPAN = /^(\d{1,4})(m|h|d)$/, MINUTES = { m: 1, h: 60, d: 1440 }, TONES = ["accent", "mid", "soft", "ink", "pill"], MAX_SHAPES = 16, MAX_PATH_CHARS = 4096, MIN_WIDTH = 0.5, MAX_WIDTH = 32, PATH = /^\s*[Mm][MLHVCSQTAZmlhvcsqtaz0-9eE \t\n,.+-]*$/, SHAPE_KEYS = ["d", "fill", "stroke", "width"], TAPS = ["onTap", "onResult"], isBag2 = (v) => typeof v === "object" && v !== null && !Array.isArray(v);
function declaresViews(name, src, module = !1) {
  return (module ? MODULE_FILE.test(name) && !TEST_FILE.test(name) : VIEW_FILE.test(name)) && (name.endsWith(".mdx") || DECLARES.test(src));
}

class Databases {
  all = [];
  #host;
  constructor(host) {
    this.#host = host;
  }
  #handles = /* @__PURE__ */ new Map;
  primary() {
    return this.#handles.get("main") ?? (this.#handles.size === 1 ? [...this.#handles.values()][0] : void 0);
  }
  define = (input) => {
    let spec = Array.isArray(input) ? { migrations: input } : input;
    if (!isBag2(spec))
      throw TypeError("defineDatabase needs { migrations, tables }");
    let file = spec.file ?? "main";
    if (typeof file !== "string")
      throw TypeError("defineDatabase: file must be a string");
    if (this.all.some((d) => d.file === file))
      throw TypeError(`defineDatabase: ${file} is defined twice`);
    let migrations = (Array.isArray(spec.migrations) ? spec.migrations : []).map((m, i) => {
      let text = Array.isArray(m) && m.every((s) => typeof s === "string") ? m.join(`;
`) : m;
      if (typeof text !== "string" || text.trim() === "")
        throw TypeError(`defineDatabase: migration ${i + 1} must be SQL text or a list of it`);
      return text;
    });
    if (migrations.length === 0)
      throw TypeError("defineDatabase needs at least one migration");
    let specs = isBag2(spec.tables) ? spec.tables : {}, tables = {};
    for (let [name, table] of Object.entries(specs)) {
      if (!isBag2(table) || !isBag2(table.columns))
        throw TypeError(`defineDatabase: table ${name} needs columns`);
      tables[name] = Object.fromEntries(Object.entries(table.columns).map(([c, t]) => [c, String(t)]));
    }
    this.all.push({ file, migrations, tables });
    let handle = this.#handle(file, migrations, specs);
    return this.#handles.set(file, handle), handle;
  };
  #handle(file, migrations, specs) {
    let ready = !1, host = () => {
      let h = this.#host();
      if (!h)
        throw Error("the database is not available here");
      return h;
    }, ensure = () => {
      let h = host();
      if (!ready)
        h.migrate(file, migrations);
      return ready = !0, h;
    }, tables = {};
    for (let [name, spec] of Object.entries(specs)) {
      let made;
      Object.defineProperty(tables, name, {
        enumerable: !0,
        get: () => made ??= host().table(file, name, { ...spec, migrate: ensure })
      });
    }
    return Object.freeze({
      file,
      tables: Object.freeze(tables),
      query: (sql, params) => ensure().query(file, sql, params),
      exec: (sql, params) => ensure().exec(file, sql, params),
      run: (sql, params) => ensure().exec(file, sql, params),
      batch: (stmts) => ensure().batch(file, stmts)
    });
  }
}
function span(what, v) {
  let [, n, unit] = SPAN.exec(String(v)) ?? [];
  if (n === void 0 || Number(n) === 0)
    throw TypeError(`${what} is a number and m, h or d, such as "5m"`);
  return Number(n) * MINUTES[unit];
}
function signalsOf(spec) {
  let on = spec.dependsOn ?? {};
  if (!isBag2(on))
    throw TypeError('dependsOn is an object, such as { clock: "5m", weather: true }');
  let other = Object.keys(on).find((k) => k !== "clock" && k !== "weather");
  if (other !== void 0)
    throw TypeError(`dependsOn takes clock and weather, not ${other}`);
  if (on.weather !== void 0 && typeof on.weather !== "boolean")
    throw TypeError("dependsOn.weather is true or false; the owner picks the place");
  return {
    ...on.clock === void 0 ? {} : { clock: span("dependsOn.clock", on.clock) },
    ...on.weather === !0 ? { weather: !0 } : {},
    ...spec.ttl === void 0 ? {} : { ttl: span("ttl", spec.ttl) }
  };
}
var signals = (params) => {
  let { clock, weather } = params;
  return { ...clock === void 0 ? {} : { clock }, ...weather === void 0 ? {} : { weather } };
};
function viewOf(what, spec) {
  if (!isBag2(spec) || typeof spec.render !== "function")
    throw TypeError(`${what} needs { render }`);
  if (spec.config !== void 0 && !isBag2(spec.config))
    throw TypeError(`${what}: config must be an object`);
  return { spec, render: spec.render };
}
var needOf = { widget: "widgets", page: "widgets", wallet: "wallet" };
function declared(spec, kind, sizes) {
  let reads = Array.isArray(spec.reads) ? spec.reads.map(String) : [], id = typeof spec.id === "string" ? { id: spec.id } : {};
  return {
    why: typeof spec.why === "string" ? spec.why : "",
    needs: ["db", needOf[kind], ...reads.map((m) => `db:read:${m}`)],
    view: { kind, sizes, ...id, ...signalsOf(spec), ...spec.config === void 0 ? {} : { config: spec.config } }
  };
}
var configOf = (spec, given) => ({
  ...spec.config,
  ...isBag2(given) ? given : void 0
});
function views(db, primary) {
  return { defineWidget: (input) => {
    let { spec, render } = viewOf("defineWidget", input), sizes = Array.isArray(spec.sizes) ? spec.sizes.map(String) : [];
    if (sizes.length === 0 || sizes.some((s) => !SIZES.includes(s)) || new Set(sizes).size !== sizes.length)
      throw TypeError(`defineWidget needs sizes, some of ${SIZES.join(", ")}`);
    return fn(declared(spec, "widget", sizes), async (params) => {
      let config = configOf(spec, params.config), states = /* @__PURE__ */ new Map, frame = frameOf(params, spec.db ?? primary() ?? db(), config, states), out = [];
      for (let size of sizes) {
        let shown = await rendering(frame, () => render({ db: spec.db ?? db(), size, config, ...signals(params) })), made = widgetOf(shown), def = made.definition;
        if (def.title === void 0 && typeof spec.title === "string")
          def.title = spec.title;
        out.push({ size, ...made });
      }
      return out.map((o) => Object.assign(o, statesOf(states)));
    });
  }, defineWallet: (input) => {
    let { spec, render } = viewOf("defineWallet", input);
    return fn(declared(spec, "wallet", []), async (params) => {
      let config = configOf(spec, params.config), frame = frameOf(params, spec.db ?? primary() ?? db(), config), items = await rendering(frame, () => render({ db: spec.db ?? db(), config, ...signals(params) }));
      if (!Array.isArray(items))
        throw TypeError("render of defineWallet must return a list of items");
      return items;
    });
  } };
}
function element(type, props) {
  if (typeof type === "string")
    throw TypeError(`<${type}> is HTML; a widget is made of <Widget>, <Face> and the blocks of popcan/widgets, a page of popcan/pages`);
  if (typeof type !== "function")
    throw TypeError("an element is neither a component nor a part of a widget");
  return type(props);
}
var jsxRuntime = {
  Fragment: (props) => props.children,
  jsx: (type, props) => element(type, props ?? {}),
  jsxs: (type, props) => element(type, props ?? {}),
  jsxDEV: (type, props) => element(type, props ?? {})
};
function propsOf(kind, props) {
  if (kind === "Capture")
    return captureProps(props);
  if (!slugged())
    return props;
  let out = {};
  for (let [k, v] of Object.entries(props))
    if (TAPS.includes(k)) {
      if (v === void 0 || v === null)
        continue;
      if (props.action !== void 0 || TAPS.some((t) => t !== k && props[t] !== void 0))
        throw TypeError(`<${kind}> takes one of action, onTap and onResult`);
      out.action = tapOf(v, `<${kind} ${k}>`);
    } else if (typeof v === "function" && (k === "action" || specOf(v) !== void 0))
      out[k] = tapOf(v, `<${kind} ${k}>`);
    else
      out[k] = v;
  return out;
}
function captureProps(props) {
  let { onResult, action, ...rest } = props;
  if (action !== void 0)
    throw TypeError("<Capture> takes onResult, an action of this module, not action");
  return { ...rest, action: actionOf(onResult, "<Capture onResult>") };
}
var part = (kind) => ({ children, ...props }) => ({ [NODE]: kind, props: propsOf(kind, props), children }), BLOCKS = {
  Scroll: "scroll",
  Prompt: "prompt",
  Check: "check",
  Counter: "counter",
  Choice: "choice",
  Reveal: "reveal",
  Timer: "timer",
  Steps: "steps",
  Heatmap: "heatmap",
  Split: "split"
}, PARTS = ["Widget", "Face", "Picture", "Figure", "Draw", "Code", "Row", "Button", "Size"], PICTURES = /* @__PURE__ */ new Set(["Picture", "Figure", "Draw"]), kindOf = (n) => n[NODE], components = Object.fromEntries([...PARTS, ...Object.keys(BLOCKS)].map((name) => [name, part(name)])), isPart = (v) => typeof v === "object" && v !== null && (NODE in v);
function flat(v, where, out = [], depth = 0) {
  if (depth > MAX_DEPTH2)
    throw TypeError(`${where} is nested too deeply`);
  if (Array.isArray(v))
    for (let x of v)
      flat(x, where, out, depth + 1);
  else if (isPart(v))
    out.push(v);
  else if (v !== void 0 && v !== null && typeof v !== "boolean")
    throw TypeError(`${where} holds ${typeof v === "object" ? "an object" : JSON.stringify(v)}; words go in props`);
  return out;
}
function leaf(n) {
  return flat(n.children, `<${n[NODE]}>`).forEach((c) => misplaced(c, n)), n.props;
}
function misplaced(child, parent) {
  throw TypeError(`<${child[NODE]}> does not go into <${parent[NODE]}>`);
}
function lists(n, into, other) {
  for (let c of flat(n.children, `<${n[NODE]}>`)) {
    let key = c[NODE] === "Row" ? "rows" : c[NODE] === "Button" ? "buttons" : void 0;
    if (key === void 0)
      other(c);
    else
      into[key] = [...into[key] ?? [], leaf(c)];
  }
}
function toneOf(v, what) {
  if (v === void 0)
    return;
  if (typeof v !== "string" || !TONES.includes(v))
    throw TypeError(`<Draw>: ${what} is one of ${TONES.join(", ")}; colours come from the palette`);
  return v;
}
function shapeOf(p) {
  if (!isBag2(p) || typeof p.d !== "string" || !PATH.test(p.d))
    throw TypeError("<Draw>: a shape is { d, fill?, stroke?, width? } with d in path commands on a 256 grid");
  let other = Object.keys(p).find((k) => !SHAPE_KEYS.includes(k));
  if (other !== void 0)
    throw TypeError(`<Draw>: a shape takes ${SHAPE_KEYS.join(", ")}, not ${other}`);
  let fill = toneOf(p.fill, "fill"), stroke = toneOf(p.stroke, "stroke");
  if (p.width !== void 0 && (typeof p.width !== "number" || !(p.width >= MIN_WIDTH && p.width <= MAX_WIDTH)))
    throw TypeError(`<Draw>: width is ${MIN_WIDTH} to ${MAX_WIDTH} on the 256 grid`);
  return {
    d: p.d,
    ...fill === void 0 ? {} : { fill },
    ...stroke === void 0 ? {} : { stroke },
    ...p.width === void 0 ? {} : { width: p.width }
  };
}
function drawOf(props) {
  let { shapes, label, ...rest } = props, odd = Object.keys(rest)[0];
  if (odd !== void 0)
    throw TypeError(`<Draw> takes shapes and label, not ${odd}`);
  if (label !== void 0 && typeof label !== "string")
    throw TypeError("<Draw>: label is text");
  if (!Array.isArray(shapes) || shapes.length === 0 || shapes.length > MAX_SHAPES)
    throw TypeError(`<Draw> needs 1 to ${MAX_SHAPES} shapes`);
  let out = shapes.map(shapeOf);
  if (out.reduce((n, p) => n + p.d.length, 0) > MAX_PATH_CHARS)
    throw TypeError(`<Draw>: at most ${MAX_PATH_CHARS} characters of path data`);
  return { kind: "draw", shapes: out, ...label === void 0 ? {} : { label } };
}
function figureOf(props) {
  let { kind, label, ...rest } = props;
  if (typeof kind !== "string" || kind === "")
    throw TypeError('<Figure> needs kind, such as "ring" or "curve"');
  if (typeof label !== "string" || label.trim() === "")
    throw TypeError("<Figure> needs label, the words a screen reader says for it");
  return { kind: "figure", figure: kind, label, ...rest };
}
function pictureOf(v) {
  if (isPart(v)) {
    if (!PICTURES.has(v[NODE]))
      throw TypeError(`<${v[NODE]}> is not a picture`);
    let props = leaf(v);
    if (v[NODE] === "Draw")
      return drawOf(props);
    if (v[NODE] === "Figure")
      return figureOf(props);
    return props;
  }
  if (isBag2(v) && v.kind === void 0 && typeof v.icon === "string")
    return { kind: "icon", ...v };
  return v;
}
function faceOf(n) {
  let face = { ...n.props };
  if (slugged() && face.action !== void 0)
    throw TypeError("<Face> has no tap of its own; put the tap on a <Button> or a <Row> inside it");
  if (face.picture !== void 0)
    face.picture = pictureOf(face.picture);
  return lists(n, face, (c) => {
    if (PICTURES.has(c[NODE]))
      face.picture = pictureOf(c);
    else if (c[NODE] === "Code")
      face.code = leaf(c);
    else if (c[NODE] === "Size") {
      let { at, ...words } = c.props;
      if (at !== "s" && at !== "m" && at !== "l")
        throw TypeError('<Size> needs at="s", "m" or "l"');
      let size = { ...words };
      lists(c, size, (x) => misplaced(x, c)), face[at] = size;
    } else
      misplaced(c, n);
  }), face;
}
function widgetOf(shown) {
  let [root, ...more] = isPart(shown) || Array.isArray(shown) ? flat(shown, "the widget") : [], def;
  if (root === void 0) {
    if (!isBag2(shown))
      throw TypeError("render of defineWidget must return a <Widget> or a definition");
    def = { ...shown };
  } else if (root[NODE] === "Face" && more.length === 0)
    def = { face: faceOf(root), blocks: [] };
  else {
    if (root[NODE] !== "Widget" || more.length > 0)
      throw TypeError("render must return one <Widget> or <Face>");
    def = { ...root.props };
    let blocks = [];
    for (let c of flat(root.children, "<Widget>")) {
      let type = BLOCKS[c[NODE]];
      if (c[NODE] === "Face" && def.face === void 0)
        def.face = faceOf(c);
      else if (type !== void 0)
        blocks.push({ ...leaf(c), type });
      else
        misplaced(c, root);
    }
    def.blocks = blocks;
  }
  let { table, ...definition } = def;
  return table === void 0 ? { definition } : { definition, table };
}
function widgetTester(fitting) {
  return async (widget, options) => {
    if (typeof widget !== "function")
      throw TypeError("testWidget takes a widget made with defineWidget");
    let shown = await widget(isBag2(options) ? options : {}), host = fitting();
    if (!Array.isArray(shown) || shown.some((v) => !isBag2(v) || typeof v.size !== "string"))
      throw TypeError("testWidget takes a widget made with defineWidget");
    if (!host?.check || !host.problems)
      throw Error("testWidget works in tests only");
    let bad = [];
    for (let v of shown) {
      let view = host.check(v.definition);
      bad.push(...host.problems(view, v.size).map((p) => `size ${v.size}: ${p}`));
    }
    if (bad.length > 0)
      throw Error(`the widget does not fit: ${[...new Set(bad)].slice(0, 10).join("; ")}`);
  };
}

// src/pages.ts
var PAGE2 = Symbol("popcan.page"), LITERAL = Symbol("popcan.literal"), MAX_DEPTH3 = 50, MODES = ["document", "qr", "photo"], NAME = /^[A-Za-z0-9_][A-Za-z0-9_-]{0,63}$/, isLiteral = (v) => typeof v === "object" && v !== null && (LITERAL in v);
function escaped(v) {
  return String(v).replaceAll(/\s+/g, " ").replaceAll(/[\\`*_[\]<>~|#]/g, "\\$&").replace(/^(\s*)([-+]|\d+(?=[.)]))(\s|[.)])/, (_, gap, mark, next) => /\d/.test(mark) ? `${gap}${mark}\\${next}` : `${gap}\\${mark}${next}`);
}
var plain = (v) => ["string", "number", "bigint"].includes(typeof v);
function dedent(text) {
  let rows = text.split(`
`), gaps = rows.slice(1).flatMap((r) => r.trim() === "" ? [] : [/^[ \t]*/.exec(r)?.[0].length ?? 0]), gap = gaps.length === 0 ? 0 : Math.min(...gaps);
  return [(rows[0] ?? "").trimStart(), ...rows.slice(1).map((r) => r.slice(gap))].join(`
`).trim();
}
function md(...parts) {
  let out = [], text = "", flush = () => {
    let body = dedent(text);
    if (body !== "")
      out.push(make("Text", { md: body }));
    text = "";
  }, add = (v, depth) => {
    if (depth > MAX_DEPTH3)
      throw TypeError("the page is nested too deeply");
    if (isLiteral(v))
      text += v[LITERAL];
    else if (plain(v))
      text += escaped(v);
    else if (Array.isArray(v))
      for (let x of v)
        add(x, depth + 1);
    else if (isPart(v))
      flush(), out.push(v);
    else if (v !== void 0 && v !== null && typeof v !== "boolean")
      throw TypeError("a page shows text, numbers and parts, not an object; name the field you want");
  };
  for (let p of parts)
    add(p, 0);
  return flush(), out;
}
var make = (kind, props) => part(kind)(props), pageComponents = Object.fromEntries(PAGE_PARTS.map((name) => [name, part(name)]));
function inside(v, where, out = [], depth = 0) {
  if (depth > MAX_DEPTH3)
    throw TypeError(`${where} is nested too deeply`);
  if (Array.isArray(v))
    for (let x of v)
      inside(x, where, out, depth + 1);
  else if (isPart(v))
    out.push(v);
  else if (plain(v)) {
    if (String(v).trim() !== "")
      out.push(make("Text", { md: escaped(v) }));
  } else if (v !== void 0 && v !== null && typeof v !== "boolean")
    throw TypeError(`${where} holds an object; name the field you want to show`);
  return out;
}
var words = (n) => inside(n.children, `<${kindOf(n)}>`).map((c) => kindOf(c) === "Text" ? textOf(c) : misplaced(c, n)).join(" ");
function textOf(n) {
  if (typeof n.props.md === "string")
    return n.props.md;
  return words(n);
}
var unescaped = (s) => s.replaceAll(/\\([!-/:-@[-`{-~])/g, "$1");
function only(n, kind) {
  return inside(n.children, `<${kindOf(n)}>`).map((c) => kindOf(c) === kind ? c : misplaced(c, n));
}
function buttonOf(n) {
  return { label: unescaped(words(n)) || void 0, ...n.props };
}
var bare = (title, blocks) => ({
  type: "widget",
  widget: { title: typeof title === "string" && title !== "" ? title.slice(0, 80) : "Data", hideHeader: !0, blocks }
}), BUILD = {
  Text: (n) => ({ type: "text", text: textOf(n) }),
  Heading: (n) => ({ type: "heading", level: 2, text: unescaped(words(n)) || void 0, ...n.props }),
  Table: (n) => {
    let { id, select, rowKey, ...table } = leaf(n);
    return { type: "table", id, select, table: { ...table, key: rowKey } };
  },
  Grid: (n) => {
    let { items, ...props } = n.props, own = only(n, "Item").map((c) => {
      let [button, ...more] = only(c, "Button");
      if (more.length > 0)
        throw TypeError("<Item> takes one <Button>");
      return button === void 0 ? c.props : Object.assign({}, c.props, { button: buttonOf(button) });
    });
    return { type: "grid", ...props, items: [...Array.isArray(items) ? items : [], ...own] };
  },
  Chart: (n) => {
    let props = leaf(n);
    return bare(props.label, [{ type: "chart", ...props }]);
  },
  Stats: (n) => {
    let { label, ...rest } = n.props, [odd] = Object.keys(rest);
    if (odd !== void 0)
      throw TypeError(`<Stats> takes label and <Stat> parts, not ${odd}`);
    return bare(label, [
      { type: "row", blocks: only(n, "Stat").map((c) => Object.assign({}, leaf(c), { type: "stat" })) }
    ]);
  },
  Blocks: (n) => {
    let { label, blocks } = leaf(n);
    if (!Array.isArray(blocks))
      throw TypeError("<Blocks> needs blocks, a list of widget blocks");
    return bare(label, blocks);
  },
  Widget: (n) => {
    let { definition, table } = widgetOf(n);
    if (table !== void 0)
      throw TypeError("a widget on a page has no table; put a <Table> beside it");
    return { type: "widget", widget: definition };
  },
  Tabs: (n) => ({
    type: "tabs",
    ...n.props,
    tabs: only(n, "Tab").map((c) => Object.assign({}, c.props, { blocks: blocksOf(c.children, "<Tab>") }))
  }),
  Image: (n) => ({ type: "image", ...leaf(n) }),
  Button: (n) => ({ type: "button", ...buttonOf(n) }),
  Ask: (n) => ({ type: "ask", ...buttonOf(n) }),
  Capture: (n) => {
    let { mode, action, label } = leaf(n), odd = Object.keys(n.props).find((k) => !["mode", "action", "label"].includes(k));
    if (odd !== void 0)
      throw TypeError(`<Capture> takes mode, onResult and label, not ${odd}`);
    if (!MODES.includes(String(mode)))
      throw TypeError(`<Capture> needs mode, one of ${MODES.join(", ")}`);
    if (typeof action !== "string")
      throw TypeError("<Capture> needs onResult, the action that gets the picture");
    return { type: "capture", mode, action, ...label === void 0 ? {} : { label } };
  }
};
function blocksOf(v, where) {
  return inside(v, where).map((n) => {
    let build = BUILD[kindOf(n)];
    if (build === void 0)
      throw TypeError(`<${kindOf(n)}> does not go into ${where}`);
    return build(n);
  });
}
var captures = (blocks) => blocks.reduce((n, b) => n + (b.type === "capture" ? 1 : 0) + (Array.isArray(b.tabs) ? b.tabs.reduce((m, t) => m + captures(t.blocks), 0) : 0), 0);
function pageOf(spec, shown) {
  let { icon, description } = spec, blocks = blocksOf(shown, "the page");
  if (captures(blocks) > 1)
    throw TypeError("a page holds at most one <Capture>");
  return { title: spec.title ?? spec.name, icon, description, blocks };
}
function checked(input) {
  if (!isBag2(input))
    throw TypeError("definePage needs { title }");
  if (input.name !== void 0 && (typeof input.name !== "string" || !NAME.test(input.name)))
    throw TypeError("definePage: name is letters, digits, dashes and underscores");
  if (!(typeof input.title === "string" && input.title.trim() !== "") && (input.title !== void 0 || input.name === void 0))
    throw TypeError("definePage needs { title }");
  if (input.load !== void 0 && typeof input.load !== "function")
    throw TypeError("definePage: load must be a function");
  return input;
}
function pages(db, primary) {
  let view = (spec, render, load) => {
    let declaredParams = paramsOf(spec.params), described = declared(spec, "page", []), shape = described.view;
    if (typeof spec.name === "string")
      shape.name = spec.name;
    if (declaredParams !== void 0)
      shape.params = declaredParams;
    return fn(described, async (params) => {
      let config = configOf(spec, params.config), given = pageParams(declaredParams, params.params, String(spec.name ?? spec.title)), input = { db: spec.db ?? db(), config, ...signals(params), params: given }, states = /* @__PURE__ */ new Map;
      return rendering(frameOf(params, spec.db ?? primary() ?? db(), config, states), async () => {
        let data = load === void 0 ? void 0 : await load(input), page = pageOf(spec, await render({ ...input, data }));
        return Object.assign(page, statesOf(states));
      });
    });
  };
  return { definePage: (input) => {
    let spec = checked(input), load = spec.load;
    if (spec.render === void 0)
      return { [PAGE2]: spec };
    return view(spec, viewOf("definePage", spec).render, load);
  }, $page: (page, render) => {
    if (!isBag2(page) || !(PAGE2 in page))
      throw TypeError("a page starts with: export const page = definePage({ title }), without render");
    let spec = page[PAGE2];
    if (spec.config !== void 0 && !isBag2(spec.config))
      throw TypeError("definePage: config must be an object");
    return view(spec, render, spec.load);
  } };
}
var pageParts = (widgetParts) => ({
  ...pageComponents,
  $md: md,
  $lit: (text) => ({ [LITERAL]: text }),
  $ui: { ...widgetParts, ...pageComponents }
});
function pageTester(host) {
  return async (page, options) => {
    if (typeof page !== "function")
      throw TypeError("testPage takes a page made with definePage");
    let tree = await page(isBag2(options) ? options : {}), check = host()?.page;
    if (!check)
      throw Error("testPage works in tests only");
    return check(tree);
  };
}

// src/schema.ts
var OPTIONAL = Symbol("optional"), typed = (type) => (o) => ({ type, ...o }), s = {
  string: typed("string"),
  number: typed("number"),
  integer: typed("integer"),
  boolean: typed("boolean"),
  any: (o) => ({ ...o }),
  array: (items, o) => ({ type: "array", items, ...o }),
  object: (props = {}, o) => {
    let properties = {}, required = [];
    for (let key of Object.keys(props).toSorted()) {
      let field = props[key];
      if (!field)
        continue;
      if (properties[key] = { ...field }, delete properties[key][OPTIONAL], !field[OPTIONAL])
        required.push(key);
    }
    return { type: "object", properties, required, additionalProperties: !1, ...o };
  },
  record: (values, o) => ({ type: "object", additionalProperties: values, ...o }),
  optional: (x) => ({ ...x, [OPTIONAL]: !0 }),
  nullable: (x) => ({ anyOf: [x, { type: "null" }] }),
  enum: (values) => ({ enum: [...values] }),
  literal: (value) => ({ const: value })
};

// src/public.ts
var OFFERED = {
  ai: ["text", "extract", "vision", "transcribe", "speak", "embed"],
  kv: ["get", "set", "delete", "list"],
  mail: ["send"],
  notify: ["send"],
  sms: ["send"]
}, SENDS = /* @__PURE__ */ new Set(["mail.send", "sms.send"]);
function sending(spec) {
  if (!Array.isArray(spec.needs) || !spec.needs.some((n) => SENDS.has(n)))
    return spec;
  return { ...spec, mutates: !0, risk: [.../* @__PURE__ */ new Set([...spec.risk ?? [], "sends"])] };
}
function publicParts(modules) {
  let call = (module, name, args) => {
    let f = modules[module]?.[name];
    if (typeof f !== "function")
      throw failure("capability", `${module}.${name}`);
    return f(...args);
  }, offered = Object.entries(OFFERED).map(([module, names]) => [
    module,
    Object.fromEntries(names.map((name) => [name, (...args) => call(module, name, args)]))
  ]);
  return {
    ...Object.fromEntries(offered),
    s,
    server: ({ input, output, ...spec }, impl) => fn({ ...sending(spec), params: input, returns: output }, (params) => working(() => impl(params))),
    bookings: (options) => ({
      free: () => call("calendar", "free", [options]),
      book: (input) => call("calendar", "book", [options, input])
    })
  };
}

// src/service.ts
var SERVICE = Symbol("popcan.service"), KEYS = {
  defineService: /* @__PURE__ */ new Set(["title", "description", "hosts", "app", "apps", "repair", "check"]),
  tool: /* @__PURE__ */ new Set(["description", "input", "output", "needs", "mutates", "risk", "timeoutMs"])
}, isBag3 = (v) => typeof v === "object" && v !== null && !Array.isArray(v);
function known2(what, spec) {
  if (!isBag3(spec))
    throw TypeError(`${what} takes an object`);
  let odd = Object.keys(spec).find((k) => !KEYS[what].has(k));
  if (odd !== void 0)
    throw TypeError(`${what} does not take ${odd}`);
  return spec;
}
function words2(what, v) {
  if (typeof v !== "string" || v.trim() === "")
    throw TypeError(`${what} is a text`);
  return v.trim();
}
function checkOf(v) {
  if (v === void 0)
    return {};
  if (!isBag3(v) || v.input !== void 0 && !isBag3(v.input))
    throw TypeError('defineService: check is { tool: "name", input: {} }');
  return { check: { tool: words2("defineService: check.tool", v.tool), input: v.input ?? {} } };
}
function defineService(input) {
  let { title, check, ...rest } = known2("defineService", input), meta = {
    ...rest,
    name: words2("defineService: title", title),
    description: words2("defineService: description", rest.description),
    service: checkOf(check)
  };
  return Object.freeze({ [SERVICE]: meta });
}
function tool(input, impl) {
  let spec = known2("tool", input);
  if (typeof impl !== "function")
    throw TypeError("tool needs options and a function");
  if (!isBag3(spec.input) || !isBag3(spec.output))
    throw TypeError("tool needs input and output, both made with s: programs read them, and answers are checked");
  let needs = Array.isArray(spec.needs) ? spec.needs.map(String) : [], { description, input: params, output: returns, ...rest } = spec;
  return fn({
    ...rest,
    why: words2("tool: description", description),
    params,
    returns,
    needs: [.../* @__PURE__ */ new Set(["db", ...needs])],
    tool: !0
  }, (given) => working(() => impl(given)));
}
function serviceParts(source) {
  return { defineService, tool, schedule: (opts, impl) => {
    if (typeof impl !== "function")
      throw TypeError("schedule needs options and a function");
    return source(opts, async (context) => (await impl(context), null));
  } };
}
function metaOfService(exports) {
  let { default: main, ...rest } = exports, meta = isBag3(main) ? main[SERVICE] : void 0;
  if (meta === void 0)
    return;
  if (Object.hasOwn(rest, "meta"))
    throw TypeError("a service has no meta of its own; defineService takes it");
  return { ...rest, meta };
}

// src/settings.ts
var NAME2 = /^[A-Za-z_][A-Za-z0-9_]{0,39}$/, MAX_SETTINGS = 24, KEYS2 = /* @__PURE__ */ new Set(["label", "default", "needed"]);
function kindOf2(v) {
  if (typeof v === "string")
    return "text";
  if (typeof v === "number" && Number.isFinite(v))
    return "number";
  if (typeof v === "boolean")
    return "switch";
  return Array.isArray(v) && v.every((e) => typeof e === "string") ? "list" : void 0;
}

class Settings {
  all = [];
  #host;
  constructor(host) {
    this.#host = host;
  }
  define = (input) => {
    if (!isBag2(input))
      throw TypeError("defineSettings needs { name: { label, default } }");
    if (this.all.length > 0)
      throw TypeError("defineSettings is called twice; keep all settings in settings.ts");
    let names = Object.keys(input);
    if (names.length === 0 || names.length > MAX_SETTINGS)
      throw TypeError(`defineSettings takes 1 to ${MAX_SETTINGS} settings`);
    for (let name of names)
      this.all.push(settingOf(name, input[name]));
    let known = (name) => {
      let s = this.all.find((x) => x.name === name);
      if (!s)
        throw TypeError(`there is no setting ${String(name).slice(0, 40)}`);
      return s;
    };
    return Object.freeze({
      get: (name) => {
        let s = known(name), v = this.#host()?.get?.(s.name);
        return kindOf2(v) === s.kind ? v : structuredClone(s.default);
      },
      ref: (name) => {
        let s = known(name);
        if (s.kind !== "text" && s.kind !== "list")
          throw TypeError(`settings.ref takes a text or a list of texts, and ${s.name} is a ${s.kind}`);
        return Object.freeze({ __setting: s.name });
      }
    });
  };
}
function settingOf(name, spec) {
  if (!NAME2.test(name))
    throw TypeError(`defineSettings: ${name.slice(0, 40)} is not a name for a setting`);
  if (!isBag2(spec) || typeof spec.label !== "string" || spec.label.trim() === "")
    throw TypeError(`defineSettings: ${name} needs a label`);
  let other = Object.keys(spec).find((k) => !KEYS2.has(k));
  if (other !== void 0)
    throw TypeError(`defineSettings: ${name} takes label, default and needed, not ${other}`);
  let kind = kindOf2(spec.default);
  if (kind === void 0)
    throw TypeError(`defineSettings: the default of ${name} is a text, a number, true or false, or a list of texts`);
  if (spec.needed !== void 0 && typeof spec.needed !== "boolean")
    throw TypeError(`defineSettings: needed of ${name} is true or false`);
  return { name, label: spec.label, kind, default: spec.default, ...spec.needed === !0 ? { needed: !0 } : {} };
}

// src/work.ts
var isBag4 = (v) => typeof v === "object" && v !== null && !Array.isArray(v), EVERY = {
  "10m": 10,
  "15m": 15,
  "30m": 30,
  hourly: 60,
  "2h": 120,
  "6h": 360,
  daily: 1440,
  weekly: 10080
}, AROUND = /^([01]\d|2[0-3]):[0-5]\d$/, HOST = /^(\*\.)?[a-z0-9]([a-z0-9-]{0,62}\.)+[a-z]{2,63}$/, MAX_HOSTS = 20, MAX_SOURCE_BYTES = 262144, NO_BODY = /* @__PURE__ */ new Set([101, 204, 205, 304]), texts2 = (v, what) => {
  if (v === void 0)
    return [];
  if (!Array.isArray(v) || v.some((x) => typeof x !== "string"))
    throw TypeError(`${what} is a list of names`);
  return v;
};
function hostsOf(v, what) {
  let hosts = texts2(v, `${what}: hosts`);
  if (hosts.length > MAX_HOSTS)
    throw TypeError(`${what}: at most ${MAX_HOSTS} hosts`);
  let bad = hosts.find((h) => !HOST.test(h));
  if (bad !== void 0)
    throw TypeError(`${what}: ${bad} is not a host name such as api.example.com`);
  return hosts;
}
function needsOf(opts, hosts, what) {
  return [.../* @__PURE__ */ new Set(["db", ...hosts.length > 0 ? ["net"] : [], ...texts2(opts.needs, `${what}: needs`)])];
}
function every(opts) {
  let period = opts.every;
  if (typeof period !== "string" || EVERY[period] === void 0)
    throw TypeError(`source needs every, one of ${Object.keys(EVERY).join(", ")}`);
  if (opts.around !== void 0 && opts.window !== void 0)
    throw TypeError("source takes around or window, not both");
  if (opts.around !== void 0) {
    if (typeof opts.around !== "string" || !AROUND.test(opts.around))
      throw TypeError('source: around is a time such as "07:30"');
    if (period !== "daily" && period !== "weekly")
      throw TypeError("source: around goes with daily or weekly");
  }
  if (opts.window !== void 0 && opts.window !== "service")
    throw TypeError('source: window is "service", the upkeep window');
  let retry = opts.retry ?? "transient";
  if (retry !== "transient" && retry !== "none")
    throw TypeError('source: retry is "transient" or "none"');
  return {
    every: period,
    minutes: EVERY[period],
    ...opts.around === void 0 ? {} : { around: opts.around },
    ...opts.window === void 0 ? {} : { window: opts.window },
    retry
  };
}
var KEYS3 = {
  source: /* @__PURE__ */ new Set(["every", "around", "window", "retry", "hosts", "needs", "why", "timeoutMs", "mutates"]),
  action: /* @__PURE__ */ new Set(["mutates", "pays", "hosts", "needs", "why", "timeoutMs"])
};
function options(what, opts, impl) {
  if (!isBag4(opts) || typeof impl !== "function")
    throw TypeError(`${what} needs options and a function`);
  let odd = Object.keys(opts).find((k) => !KEYS3[what].has(k));
  if (odd !== void 0)
    throw TypeError(`${what} does not take ${odd}`);
  return opts;
}
var common = (opts, needs) => ({
  why: typeof opts.why === "string" ? opts.why : "",
  needs,
  ...opts.timeoutMs === void 0 ? {} : { timeoutMs: opts.timeoutMs }
});
function work2(context) {
  return { source: (opts, impl) => {
    let o = options("source", opts, impl);
    if (o.mutates !== void 0 && typeof o.mutates !== "boolean")
      throw TypeError("source: mutates is true or false");
    let hosts = hostsOf(o.hosts, "source"), spec = {
      ...common(o, needsOf(o, hosts, "source")),
      mutates: o.mutates === !0,
      source: { ...every(o), hosts }
    };
    return fn(spec, async (params) => {
      let data = await working(() => impl(context(params))), text = JSON.stringify(data ?? null);
      if (Buffer.byteLength(text) > MAX_SOURCE_BYTES)
        throw failure("tooLarge", "source data over 256 KiB");
      return data ?? null;
    });
  }, action: (opts, impl) => {
    let o = options("action", opts, impl);
    if (typeof o.mutates !== "boolean")
      throw TypeError("action needs mutates: true or false");
    if (o.pays !== void 0 && typeof o.pays !== "boolean")
      throw TypeError("action: pays is true or false");
    let hosts = hostsOf(o.hosts, "action"), spec = {
      ...common(o, needsOf(o, hosts, "action")),
      mutates: o.mutates,
      ...o.pays === !0 ? { risk: ["pays"] } : {},
      action: { pays: o.pays === !0, hosts }
    };
    return fn(spec, (params) => working(() => impl(context(params), params.input)));
  } };
}
function headersOf(v) {
  if (v === void 0 || v === null)
    return {};
  if (v instanceof Headers)
    return Object.fromEntries(v.entries());
  if (Array.isArray(v))
    return Object.fromEntries(v.map((p) => [String(p[0]), String(p[1])]));
  if (isBag4(v))
    return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, String(x)]));
  throw TypeError("fetch: headers are an object");
}
function bodyOf(v) {
  if (v === void 0 || v === null)
    return;
  if (typeof v === "string")
    return v;
  if (v instanceof URLSearchParams)
    return v.toString();
  throw TypeError("fetch: the body is text; JSON.stringify an object first");
}
function responseOf(a, asked) {
  let status = Number(a.status);
  if (!Number.isInteger(status) || status < 200 || status > 599)
    throw TypeError("fetch: the server gave no answer");
  let text = typeof a.body === "string" ? a.body : "", bytes = a.encoding === "base64" ? Buffer.from(text, "base64") : text, headers = isBag4(a.headers) ? Object.fromEntries(Object.entries(a.headers).map(([k, v]) => [k, String(v)])) : {}, res = new Response(NO_BODY.has(status) ? null : bytes, { status, headers });
  return Object.defineProperty(res, "url", { value: typeof a.url === "string" ? a.url : asked }), res;
}
function fetchShim(http) {
  return async (input, init) => {
    if (!atWork())
      throw Error('fetch works in a source, an action, a tool, a schedule or a server function of a page; elsewhere use http from "popcan"');
    let call = http();
    if (call === void 0)
      throw Error('fetch needs "net" and the host in meta.hosts');
    let req = input instanceof Request ? input : void 0, url = typeof input === "string" ? input : input instanceof URL ? input.href : req?.url;
    if (url === void 0)
      throw TypeError("fetch takes an address");
    let o = isBag4(init) ? init : {}, method = typeof o.method === "string" ? o.method.toUpperCase() : req?.method ?? "GET", headers = { ...headersOf(req?.headers), ...headersOf(o.headers) }, body = bodyOf(o.body ?? (req && req.body !== null ? await req.text() : void 0)), opts = {
      ...method === "GET" ? {} : { method },
      ...Object.keys(headers).length === 0 ? {} : { headers },
      ...body === void 0 ? {} : { body },
      ...o.key === void 0 ? {} : { key: o.key }
    };
    return responseOf(call(url, opts), url);
  };
}

// src/session.ts
var PAGES = "popcan/pages", WIDGETS = "popcan/widgets", PUBLIC = "popcan/public", SERVICE2 = "popcan/service", SDK = /* @__PURE__ */ new Set([
  "popcan",
  PUBLIC,
  SERVICE2,
  "popcan/test",
  WIDGETS,
  PAGES,
  "popcan/jsx-runtime",
  "popcan/jsx-dev-runtime"
]), FIT = "fit", DEVICE_GLOBALS = ["withApp", "switchTo", "atomic"], MAX_NAME = 200, MAX_CHECK_NAME = 80, MAX_TESTS = 500, MAX_PLACES = 3, MAX_TEXT = 2000, HOST_FILE = ".popcan/host.js", NPM_FILE = ".popcan/npm.js", MAX_NPM = 4194304, NPM_NAME = /^(@[a-z0-9~-][a-z0-9._~-]*\/)?[a-z0-9~-][a-z0-9._~-]*$/, INDEX2 = ["index.tsx", "index.ts"], BUILTIN = /* @__PURE__ */ new Set(["bun", ...builtinModules.map((m) => m.replace(/^node:/, ""))]), WRITES2 = /* @__PURE__ */ new Set(["db.exec", "db.batch"]);

class Session {
  #wire;
  #req;
  #root;
  #views = [];
  #index;
  #databases = new Databases(() => {
    return;
  });
  #settings = new Settings(() => {
    return;
  });
  #reached = {};
  #calls = 0;
  #lines = 0;
  #npm;
  constructor(wire, req, root) {
    this.#wire = wire, this.#req = req, this.#root = root, this.#npm = packages(req);
  }
  async run() {
    let entry = this.#prepare();
    this.#clock(), await this.#install();
    let exports = this.#own(await this.#load(entry)), name = this.#req.fn ?? "";
    switch (this.#req.op) {
      case "describe": {
        let all = await this.#all(exports);
        return this.#json({
          ...describeModule(all),
          databases: this.#databases.all,
          settings: this.#settings.all
        });
      }
      case "call": {
        let all = Object.hasOwn(exports, name) && !this.#module ? this.#placed(exports) : await this.#all(exports);
        if (Object.hasOwn(all, name) && isView(all[name]))
          onlyViews();
        return { value: this.#json(await invoke(all, name, this.#req.params ?? "")) };
      }
      default:
        if (this.#index === void 0)
          this.#placed(exports);
        else
          await this.#all(this.#own(await this.#load(this.#index)));
        return { outcomes: await this.#tests() };
    }
  }
  get #module() {
    return this.#req.layout === "module";
  }
  #own(exports) {
    let service = metaOfService(exports);
    if (service !== void 0)
      return service;
    let kind = specOf(exports.default)?.view?.kind;
    if (!this.#module || kind === void 0)
      return exports;
    let { default: main, ...rest } = exports;
    if (Object.hasOwn(rest, kind))
      throw failure("script", `two exports are named ${kind}`);
    return { ...rest, [kind]: main };
  }
  #placed(all) {
    return nameAll(all), locate(this.#req.slug), all;
  }
  async#all(exports) {
    let all = await this.#withViews(exports);
    nameAll(all);
    let named = /* @__PURE__ */ new Map;
    for (let v of Object.values(all)) {
      let view = specOf(v)?.view;
      if (view?.kind !== "page")
        continue;
      let route = view.name ?? (exportName(v) ?? "").replace(/^page_/, "");
      if (named.has(route))
        throw failure("script", `two pages are named ${clip(route, MAX_NAME)}`);
      named.set(route, view.params);
    }
    return locate(this.#req.slug, named), all;
  }
  async#load(file) {
    return await import(join(this.#root, writtenAs(file))).catch((e) => {
      throw e instanceof AggregateError || e?.name === "BuildMessage" ? compileFailure(file, problemsFrom(file, e)) : e;
    });
  }
  async#withViews(exports) {
    let out = { ...exports };
    for (let file of this.#views)
      for (let [name, v] of Object.entries(await this.#load(file))) {
        let base = posix2.basename(file, extname2(file)).replaceAll(/\W/g, "_"), as = name !== "default" ? name : extname2(file) === ".mdx" ? `page_${base}` : base;
        if (!(isView(v) || isWork(v)) || out[as] === v)
          continue;
        if (Object.hasOwn(out, as))
          throw failure("script", `two exports are named ${clip(as, MAX_NAME)}`);
        out[as] = v;
      }
    return out;
  }
  #prepare() {
    let { files, limits } = this.#req, names = Object.keys(files);
    if (names.length > limits.files)
      throw failure("tooLarge", "too many files");
    for (let name of names)
      if (cleanPath(name), Buffer.byteLength(files[name] ?? "") > limits.sourceBytes)
        throw failure("tooLarge", "file too large");
    let has = (name) => Object.hasOwn(files, name), entry = resolveEntry(this.#req.entry ?? "", has), seen = /* @__PURE__ */ new Set([entry]);
    if (this.#module && this.#req.op === "test")
      this.#index = INDEX2.find((n) => n !== entry && has(n));
    if (this.#index !== void 0)
      seen.add(this.#index);
    if (this.#req.op !== "test" || this.#index !== void 0) {
      let dir = dirname(entry) === "." ? "" : `${dirname(entry)}/`;
      this.#views = names.filter((n) => n !== entry && n.startsWith(dir) && declaresViews(n.slice(dir.length), files[n] ?? "", this.#module)).toSorted();
      for (let name of this.#views)
        seen.add(name);
    }
    for (let name of seen) {
      let src = files[name] ?? "", problems = compileProblems(name, src);
      if (problems.length > 0)
        throw compileFailure(name, problems);
      for (let spec of importsOf(name, src))
        if (!SDK.has(spec) && !this.#npm.has(spec))
          seen.add(resolveImport(spec, name, has));
    }
    for (let name of seen)
      this.#write(writtenAs(name), loadable(name, files[name] ?? ""));
    return entry;
  }
  #write(name, src) {
    let path = join(this.#root, name);
    mkdirSync(dirname(path), { recursive: !0 }), writeFileSync(path, src);
  }
  #clock() {
    let { now, rand } = this.#req, read = () => now ? this.#wire.ask({ kind: "now" }).number ?? 0 : 0;
    globalThis.Date = new Proxy(Date, {
      construct: (target, args, self) => Reflect.construct(target, args.length === 0 ? [read()] : args, self),
      apply: (target) => new target(read()).toString(),
      get: (target, key) => key === "now" ? read : Reflect.get(target, key)
    }), Math.random = () => rand ? this.#wire.ask({ kind: "rand" }).number ?? 0 : 0;
  }
  async#install() {
    let sdk = { fn, s, test, expect };
    sdk.log = (...args) => this.#log("info", args), sdk.warn = (...args) => this.#log("warn", args);
    let checkpoint = (name, opts) => this.#checkpoint(name, opts, !1);
    checkpoint.soft = (name, opts) => this.#checkpoint(name, opts, !0);
    let globals = { step: this.#stepper(), checkpoint, assert: this.#assert.bind(this) }, { [FIT]: fit, ...modules } = await this.#modules();
    this.#databases = new Databases(() => modules.db), this.#settings = new Settings(() => modules.settings);
    let primary = () => this.#databases.primary(), context = (params) => ({
      db: primary() ?? modules.db,
      config: isBag2(params.config) ? params.config : {}
    });
    Object.assign(sdk, views(() => modules.db, primary), pages(() => modules.db, primary), work2(context), hooks, components, {
      testPage: pageTester(() => fit),
      defineDatabase: this.#databases.define,
      defineSettings: this.#settings.define,
      testWidget: widgetTester(() => fit)
    });
    for (let key of DEVICE_GLOBALS) {
      let f = modules.devices?.[key];
      if (f !== void 0)
        globals[key] = f;
    }
    for (let name of Object.values(this.#req.files).flatMap(sdkNames))
      if (/^[\w$]+$/.test(name))
        sdk[name] ??= void 0;
    Object.assign(sdk, modules, globals), Object.assign(globalThis, globals);
    let service = { ...sdk, ...serviceParts(sdk.source) }, pageServer = { ...publicParts(modules), defineDatabase: this.#databases.define };
    Bun.plugin({
      name: "popcan",
      setup(build) {
        for (let name of SDK) {
          let all = name === PAGES ? { ...sdk, ...pageParts(components) } : name === WIDGETS ? { ...sdk, ...pageComponents } : name === PUBLIC ? pageServer : name === SERVICE2 ? service : sdk, exports = name.startsWith("popcan/jsx-") ? jsxRuntime : { ...all, default: all };
          build.module(name, () => ({ loader: "object", exports }));
        }
      }
    }), this.#packages();
    let http = modules.http?.fetch;
    lockdown((level, args) => this.#log(level, args), fetchShim(() => http));
  }
  #packages() {
    if (this.#npm.size === 0)
      return;
    this.#write(NPM_FILE, this.#req.npm?.code ?? "");
    let file = join(this.#root, NPM_FILE), all, load = () => all ??= import(file).then((m) => m.default ?? {}), names = this.#npm;
    Bun.plugin({
      name: "popcan-npm",
      setup(build) {
        for (let name of names)
          build.module(name, async () => {
            let exports = (await load())[name];
            if (exports === void 0)
              throw failure("notFound", `the bundle has no ${clip(name, MAX_NAME)}`);
            return { loader: "object", exports };
          });
      }
    });
  }
  async#modules() {
    let out = {};
    for (let [module, names] of Object.entries(this.#req.modules ?? {}))
      out[module] = Object.fromEntries(names.map((name) => [name, (...args) => this.#host(module, name, args)]));
    let js = Object.entries(this.#req.js ?? {});
    if (js.length > 0) {
      let body = js.map(([module, fns]) => {
        let entries = Object.entries(fns).map(([name, src]) => `${JSON.stringify(name)}: (${src})`);
        return `${JSON.stringify(module)}: { ${entries.join(`,
`)} }`;
      });
      this.#write(HOST_FILE, `export default { ${body.join(`,
`)} }
`);
      let trusted = await import(join(this.#root, HOST_FILE));
      for (let [module, fns] of Object.entries(trusted.default)) {
        let target = out[module] ??= {};
        for (let [name, f] of Object.entries(fns))
          target[name] = f.bind(target);
      }
    }
    return out;
  }
  #spend(what) {
    if (this.#req.op === "describe")
      throw failure("describe", what);
    if (this.#calls++, this.#calls > this.#req.limits.hostCalls)
      throw failure("tooLarge", "host calls");
  }
  #json(v) {
    let text = JSON.stringify(v);
    if (text === void 0)
      return null;
    if (Buffer.byteLength(text) > this.#req.limits.valueBytes)
      throw failure("tooLarge", "value too large");
    return JSON.parse(text);
  }
  #host(module, name, args) {
    if (pure() && (module === "http" || WRITES2.has(`${module}.${name}`)))
      throw failure("capability", `a render only reads; ${module}.${name} belongs in a source or an action`);
    return this.#spend(`${module}.${name}`), this.#wire.ask({ kind: "host", module, fn: name, args: args.map((a) => this.#json(a)) }).value ?? null;
  }
  #log(level, args) {
    if (this.#req.op === "describe" || this.#lines >= this.#req.limits.logLines)
      return;
    this.#lines++, this.#wire.send({ kind: "log", level, text: clip(args.map(shown).join(" "), MAX_TEXT) });
  }
  #places(stack, most) {
    let root = this.#root + sep, out = [];
    for (let row of stack.split(`
`)) {
      let at = row.indexOf(root), [, path, line] = at < 0 ? [] : /^(.+?):(\d+):\d+\)?$/.exec(row.slice(at + root.length)) ?? [], file = path?.replace(/\.mdx\.tsx$/, ".mdx");
      if (file !== void 0 && Object.hasOwn(this.#req.files, file))
        out.push({ file, line: Number(line) });
      if (out.length === most)
        break;
    }
    return out;
  }
  #where() {
    return this.#places(Error("where").stack ?? "", 1)[0] ?? { file: "", line: 0 };
  }
  #checkpoint(name, opts, soft) {
    if (this.#spend("checkpoint"), !this.#req.run)
      throw failure("script", "checkpoints are not available here");
    let at = this.#where(), m = {
      kind: "checkpoint",
      name: clip(String(name), MAX_CHECK_NAME),
      soft,
      opts: this.#json(opts),
      ...at
    }, passed = this.#wire.ask(m).value ?? null;
    if (passed !== null)
      this.#reached.checkpoint = clip(String(name), MAX_CHECK_NAME);
    return passed;
  }
  #assert(name, ok, data) {
    if (ok)
      return;
    let check = { name: clip(String(name), MAX_CHECK_NAME), kind: "assert", ...this.#where() }, observed = JSON.stringify(data), text = `scripthost: checkpoint ${JSON.stringify(check.name)} failed: assert at ${check.file}:${check.line}`, extra = observed === void 0 || observed === "null" || observed.length > 4096 ? {} : { observed: data };
    throw new Failure({ text, kinds: ["checkpoint", "script"], check: { ...check, ...extra } });
  }
  #stepper() {
    let depth = 0, end = (label, failed, v) => {
      if (!this.#req.run)
        return;
      let value;
      try {
        value = failed ? void 0 : this.#json(v);
      } catch {
        value = void 0;
      }
      this.#wire.send({ kind: "stepEnd", label, value, failed });
    };
    return (name, f) => {
      let label = clip(String(name), MAX_NAME);
      if (this.#req.op !== "describe")
        this.#wire.send({ kind: "step", label }), this.#reached.step = label;
      if (typeof f !== "function")
        return;
      if (this.#req.op === "describe")
        throw failure("describe", "step");
      let top = depth === 0;
      if (top && this.#req.run) {
        let plan = this.#wire.ask({ kind: "stepBegin", label });
        if (plan.skip)
          return plan.value ?? null;
      }
      depth++;
      let settle = (failed, v) => {
        if (depth--, top)
          end(label, failed, v);
      }, r;
      try {
        r = f();
      } catch (e) {
        throw settle(!0), e;
      }
      if (typeof r?.then !== "function")
        return settle(!1, r), r;
      return (async () => {
        try {
          let v = await r;
          return settle(!1, v), v;
        } catch (e) {
          throw settle(!0), e;
        }
      })();
    };
  }
  async#tests() {
    let out = [];
    for (let t of tests.slice(0, MAX_TESTS)) {
      let start = Date.now(), error, where = {};
      this.#reached = {};
      try {
        await t.run({});
      } catch (e) {
        error = clip(errorOf(e).text, MAX_TEXT), where = { at: this.#places(stackOf(e), MAX_PLACES), ...this.#reached };
      }
      let millis = Math.trunc(Date.now() - start);
      out.push({ name: clip(t.name, MAX_NAME), ok: error === void 0, error, millis, ...where });
    }
    return out;
  }
}
function packages(req) {
  let npm = req.npm;
  if (npm === void 0)
    return /* @__PURE__ */ new Set;
  if (!Array.isArray(npm.imports) || typeof npm.code !== "string" || Buffer.byteLength(npm.code) > MAX_NPM)
    throw failure("tooLarge", "packages");
  let names = new Set(npm.imports);
  for (let name of names) {
    if (typeof name !== "string" || name.length > 214 || !NPM_NAME.test(name) || SDK.has(name) || name.startsWith("popcan"))
      throw failure("badPath", "package name");
    if (BUILTIN.has(name))
      throw failure("badPath", `${name} is a module of Node or Bun, not a package`);
  }
  return names;
}
function shown(v) {
  if (typeof v === "object" && v !== null && !(v instanceof Error))
    try {
      return JSON.stringify(v) ?? "undefined";
    } catch {
      return "[object]";
    }
  return String(v);
}
function stackOf(e) {
  try {
    let stack = e?.stack;
    return typeof stack === "string" ? stack : "";
  } catch {
    return "";
  }
}
function errorOf(e) {
  if (e instanceof Failure)
    return e.wire;
  if (e instanceof RangeError && /call stack/i.test(e.message))
    return failure("tooLarge", "call stack").wire;
  if (e instanceof Error && /out of memory/i.test(e.message))
    return failure("tooLarge", "memory").wire;
  let text;
  try {
    text = String(e?.message ?? e);
  } catch {
    text = "unknown error";
  }
  if (/^export '.+' not found in '/.test(text))
    text += "; re-export a type with: export type { ... } from";
  return failure("script", clip(text, MAX_TEXT)).wire;
}

// src/main.ts
var wire = new Channel, finished = !1;
function finish(m) {
  if (!finished) {
    finished = !0;
    try {
      wire.send({ kind: "done", ...m });
    } catch (e) {
      wire.send({ kind: "done", err: errorOf(e) });
    }
  }
  process.exit(0);
}
async function execute(req) {
  if (!Number.isInteger(req.version) || req.version < MIN_VERSION || req.version > VERSION)
    throw failure("panic", "protocol version");
  switch (req.op) {
    case "lint":
      return { problems: lint(req.files, req.limits, req.layout) };
    case "checks":
      return { checks: findChecks(req.files, req.limits) };
    case "analyze":
      if (!req.spec)
        throw failure("panic", "no lint spec");
      return { problems: analyze(req.files, req.spec, req.limits) };
    default:
      return new Session(wire, req, process.cwd()).run();
  }
}
process.on("unhandledRejection", () => {});
process.on("uncaughtException", (e) => finish({ err: errorOf(e) }));
process.on("beforeExit", () => finish({ err: failure("pending").wire }));
execute(wire.read()).then(finish, (e) => finish({ err: errorOf(e) }));
