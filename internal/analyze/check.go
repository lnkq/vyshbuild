package analyze

import (
	"archive/zip"
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"path"
	"strings"

	"vyshbuild/internal/api"
)

func check(filename string, content []byte) (bool, string) {
	if len(content) == 0 {
		return false, "Файл пуст."
	}

	switch strings.ToLower(path.Ext(filename)) {
	case ".go":
		if hasMain(filename, content) && !strings.HasSuffix(filename, "_test.go") {
			return true, "Найдена точка входа func main() в пакете main."
		}
		return false, "Ожидается синтаксически корректный Go-файл с package main и func main()."
	case ".zip":
		return checkZIP(content)
	default:
		return false, "Поддерживаются исходники .go и архивы .zip с Go-проектом."
	}
}

func checkZIP(content []byte) (bool, string) {
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return false, "Не удалось открыть ZIP-архив."
	}
	if len(archive.File) > 500 {
		return false, "В ZIP-архиве больше 500 записей."
	}

	remaining := int64(api.MaxFileSize)
	for _, entry := range archive.File {
		if !entry.Mode().IsRegular() || !fs.ValidPath(entry.Name) || strings.Contains(entry.Name, "\\") ||
			!strings.HasSuffix(entry.Name, ".go") || strings.HasSuffix(entry.Name, "_test.go") {
			continue
		}
		if entry.UncompressedSize64 > uint64(remaining) {
			return false, "Go-исходники в архиве превышают 5 МиБ после распаковки."
		}

		file, err := entry.Open()
		if err != nil {
			return false, "Не удалось открыть Go-файл в архиве."
		}
		source, err := io.ReadAll(io.LimitReader(file, remaining+1))
		file.Close()
		if err != nil {
			return false, "Не удалось прочитать Go-файл в архиве."
		}
		remaining -= int64(len(source))
		if remaining < 0 {
			return false, "Go-исходники в архиве превышают 5 МиБ после распаковки."
		}
		if hasMain(entry.Name, source) {
			return true, "В архиве найдена точка входа: " + entry.Name
		}
	}
	return false, "В архиве нет синтаксически корректного Go-файла с package main и func main()."
}

func hasMain(filename string, content []byte) bool {
	file, err := parser.ParseFile(token.NewFileSet(), filename, content, parser.SkipObjectResolution)
	if err != nil || file.Name.Name != "main" {
		return false
	}

	for _, declaration := range file.Decls {
		fn, ok := declaration.(*ast.FuncDecl)
		if ok && fn.Recv == nil && fn.Name.Name == "main" && fn.Body != nil &&
			fn.Type.TypeParams.NumFields() == 0 && fn.Type.Params.NumFields() == 0 && fn.Type.Results.NumFields() == 0 {
			return true
		}
	}
	return false
}
