package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/ioutil"
	"math/rand"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ObfuscateStrings obfuscates all string literals, function names, variable names, and type names in the provided Go file.
func ObfuscateStrings(inputFile, outputFile string) error {
	contents, err := ioutil.ReadFile(inputFile)
	if err != nil {
		return err
	}

	set := token.NewFileSet()
	file, err := parser.ParseFile(set, inputFile, contents, 0)
	if err != nil {
		return err
	}

	obfuscator := &codeObfuscator{
		Contents: contents,
		FileSet:  set,
		Nodes:    make([]*ast.BasicLit, 0),
		FuncMap:  make(map[string]string), // Initialize function map
		VarMap:   make(map[string]string), // Initialize variable map
		TypeMap:  make(map[string]string), // Initialize type map
		SkipList: map[string]bool{ // Critical variables/functions to be skipped
			"LoadDll":         true,
			"main":            true,
			"dllcrypt32":      true,
			"dllkernel32":     true,
			"procDecryptData": true,
			"procLocalFree":   true,
		},
		ImportList: make(map[string]bool), // Initialize import list map
	}

	// Walk through all declarations in the file to collect string literals, function declarations, variable declarations, and type declarations
	for _, decl := range file.Decls {
		ast.Walk(obfuscator, decl)
	}

	// Obfuscate the collected string literals, function names, variable names, and types
	newCode, err := obfuscator.Obfuscate()
	if err != nil {
		return err
	}

	// Write the obfuscated code to the output file
	return ioutil.WriteFile(outputFile, newCode, 0755)
}

type codeObfuscator struct {
	Contents   []byte
	Nodes      []*ast.BasicLit
	FileSet    *token.FileSet
	FuncMap    map[string]string // Map to track original function names and their obfuscated names
	VarMap     map[string]string // Map to track original variable names and their obfuscated names
	TypeMap    map[string]string // Map to track original type names and their obfuscated names
	SkipList   map[string]bool   // Set of variables/functions that should not be obfuscated
	ImportList map[string]bool   // Set of imported package names to skip
}

func (c *codeObfuscator) Visit(n ast.Node) ast.Visitor {
	switch x := n.(type) {
	case *ast.BasicLit:
		// Collect string literals for obfuscation
		if x.Kind == token.STRING {
			c.Nodes = append(c.Nodes, x)
		}
	case *ast.FuncDecl:
		// Rename function names (except critical ones or those prefixed with imported packages)
		if _, exists := c.SkipList[x.Name.Name]; !exists && !c.isImportedPrefix(x.Name.Name) {
			originalName := x.Name.Name
			randomized := randomString()
			c.FuncMap[originalName] = randomized
			x.Name.Name = randomized
		}

		// Obfuscate function parameters
		for _, param := range x.Type.Params.List {
			for _, paramName := range param.Names {
				if _, exists := c.SkipList[paramName.Name]; !exists && !c.isImportedPrefix(paramName.Name) {
					originalName := paramName.Name
					randomized := randomString()
					c.VarMap[originalName] = randomized
					paramName.Name = randomized
				}
			}
		}

		// Obfuscate return types (if any)
		if x.Type.Results != nil {
			for _, result := range x.Type.Results.List {
				if result.Names != nil {
					for _, returnName := range result.Names {
						if _, exists := c.SkipList[returnName.Name]; !exists && !c.isImportedPrefix(returnName.Name) {
							originalName := returnName.Name
							randomized := randomString()
							c.VarMap[originalName] = randomized
							returnName.Name = randomized
						}
					}
				}
			}
		}
	case *ast.GenDecl:
		// Skip import declarations (don't obfuscate anything in imports)
		if x.Tok == token.IMPORT {
			for _, spec := range x.Specs {
				if importSpec, ok := spec.(*ast.ImportSpec); ok {
					// Extract imported package name
					if importSpec.Name != nil {
						c.ImportList[importSpec.Name.Name] = true
					} else {
						path := strings.Trim(importSpec.Path.Value, `"`)

						pkg := path[strings.LastIndex(path, "/")+1:]
						c.ImportList[pkg] = true
					}
				}
			}
			return nil
		}
		for _, spec := range x.Specs {
			if vs, ok := spec.(*ast.ValueSpec); ok {
				// Rename variable names, but skip the ones in SkipList or with imported prefixes
				for _, name := range vs.Names {
					if _, ok := c.SkipList[name.Name]; !ok && !c.isImportedPrefix(name.Name) {
						originalName := name.Name
						randomized := randomString()
						c.VarMap[originalName] = randomized
						name.Name = randomized
					}
				}
			} else if ts, ok := spec.(*ast.TypeSpec); ok {
				// Rename type names, but skip critical types
				if _, exists := c.SkipList[ts.Name.Name]; !exists {
					originalName := ts.Name.Name
					randomized := randomString()
					c.TypeMap[originalName] = randomized
					ts.Name.Name = randomized
				}
			}
		}
	}
	return c
}

// Check if the name has a prefix that matches any imported package
func (c *codeObfuscator) isImportedPrefix(name string) bool {
	for pkg := range c.ImportList {
		if strings.HasPrefix(name, pkg+".") {
			return true
		}
	}
	return false
}

func (c *codeObfuscator) Obfuscate() ([]byte, error) {
	// Sort the string literals by their position in the source code
	sort.Sort(byPos(c.Nodes))

	parsedStrings := make([]string, len(c.Nodes))
	// Unquote all string literals
	for i, n := range c.Nodes {
		var err error
		parsedStrings[i], err = strconv.Unquote(n.Value)
		if err != nil {
			return nil, err
		}
	}

	var lastIndex int
	var result bytes.Buffer
	data := c.Contents

	// Replace all string literals with their obfuscated counterparts
	for i, node := range c.Nodes {
		strVal := parsedStrings[i]
		startIdx := int(node.Pos()) - 1
		endIdx := int(node.End()) - 1
		result.Write(data[lastIndex:startIdx])

		// Insert obfuscated string code
		result.Write(obfuscatedStringCode(strVal))
		lastIndex = endIdx
	}

	// Append the remaining part of the code after the last string literal
	result.Write(data[lastIndex:])

	// Replace function names, variable names, and type names in the entire code (after string replacements)
	resultCode := result.Bytes()
	codeStr := string(resultCode)
	codeStr = replaceIdentifiers(codeStr, c.FuncMap, c.VarMap, c.TypeMap)

	// Inject bloater code at the last closing brace of the entire file
	codeStr = injectBloaterCode(codeStr)

	// Return the fully reconstructed code
	return []byte(codeStr), nil
}

// byPos sorts string literals by their position in the source code
type byPos []*ast.BasicLit

func (b byPos) Len() int {
	return len(b)
}

func (b byPos) Less(i, j int) bool {
	return b[i].Pos() < b[j].Pos()
}

func (b byPos) Swap(i, j int) {
	b[i], b[j] = b[j], b[i]
}

func obfuscatedStringCode(str string) []byte {
	var res bytes.Buffer

	// Generate a more complex, unique random seed based on time and string length
	entropy := rand.Intn(1000) + len(str)
	rand.Seed(time.Now().UnixNano() + int64(entropy))

	// Randomize variable names
	complexMaskVar := randomString()
	encodedDataVar := randomString()
	decodedDataVar := randomString()

	// Create a random mask based on the string length
	maskLength := len(str) + rand.Intn(5) - 2 // +/- 2 characters from string length
	if maskLength < 1 {
		maskLength = 1 // Ensure the mask length is always at least 1
	}

	// Create a random mask (byte array)
	mask := make([]byte, maskLength)
	for i := range mask {
		mask[i] = byte(rand.Intn(256)) // Random mask values between 0 and 255
	}

	// Create a secondary mask with randomized complexity (XOR of mask with random values)
	secondaryMask := make([]byte, maskLength)
	for i := range secondaryMask {
		secondaryMask[i] = mask[i] ^ byte(rand.Intn(256)) // XOR the mask with random values
	}

	// Start the function body
	res.WriteString("(func() string {\n")

	// Define the complex mask with variability
	res.WriteString(fmt.Sprintf("%s := []byte{", complexMaskVar))
	for i, m := range secondaryMask {
		if i != 0 {
			res.WriteString(", ")
		}
		res.WriteString(fmt.Sprintf("%d", m))
	}
	res.WriteString("}\n")

	// Obfuscate the string with a multi-step XOR process
	res.WriteString(fmt.Sprintf("%s := []byte{", encodedDataVar))
	for i, x := range []byte(str) {
		if i != 0 {
			res.WriteString(", ")
		}

		// Apply XOR with complex mask
		obfuscatedByte := x ^ secondaryMask[i%len(secondaryMask)] // XOR with secondary mask
		res.WriteString(fmt.Sprintf("%d", obfuscatedByte))
	}
	res.WriteString("}\n")

	res.WriteString(fmt.Sprintf("%s := make([]byte, len(%s))\n", decodedDataVar, encodedDataVar))
	res.WriteString(fmt.Sprintf("for i, ed := range %s {\n", encodedDataVar))
	res.WriteString(fmt.Sprintf("    %s[i] = ed ^ %s[i %% len(%s)]\n", decodedDataVar, complexMaskVar, complexMaskVar))
	res.WriteString("}\n")

	// Return the decoded string
	res.WriteString("return string(" + decodedDataVar + ")\n")
	res.WriteString("}())")

	// Return the obfuscated code
	return res.Bytes()
}

func randomString() string {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	length := 3000
	var randomStr strings.Builder

	// Ensure the first character is a letter
	randomStr.WriteByte(charset[rand.Intn(52)]) // 52 letters (26 uppercase + 26 lowercase)

	// Then generate the rest of the characters
	for i := 1; i < length; i++ {
		randomStr.WriteByte(charset[rand.Intn(len(charset))])
	}

	return randomStr.String()
}

// replaceIdentifiers replaces all function names, variable names, and type names in the code
func replaceIdentifiers(code string, funcMap map[string]string, varMap map[string]string, typeMap map[string]string) string {
	// Replace function names
	for oldName, newName := range funcMap {
		code = strings.ReplaceAll(code, oldName, newName)
	}

	// Replace variable names
	for oldName, newName := range varMap {
		code = strings.ReplaceAll(code, oldName, newName)
	}

	// Replace type names
	for oldName, newName := range typeMap {
		code = strings.ReplaceAll(code, oldName, newName)
	}

	return code
}

// injectBloaterCode adds bloater functions to the end of the entire file
func injectBloaterCode(code string) string {
	// Generate bloater functions
	bloaterCode := generateBloaterCode()

	// Find the last closing brace of the entire file
	lastBraceIdx := strings.LastIndex(code, "}")
	if lastBraceIdx == -1 {
		return code // No closing brace found, return original code
	}

	// Insert bloater code just before the last closing brace
	code = code[:lastBraceIdx] + "\n" + bloaterCode + "\n" + code[lastBraceIdx:]
	return code
}

// generateBloaterCode adds random functions that do nothing to increase code size and complexity
func generateBloaterCode() string {
	var bloaterCode strings.Builder
	// Create multiple bloater functions
	for i := 0; i < 50; i++ { // Add 50 bloater functions
		funcName := randomString()
		// Assign each bloater function to a variable and call it
		bloaterCode.WriteString(fmt.Sprintf(`
	var %s = func() {
		var a int
		for i := 0; i < 1000; i++ {
			a += i // Just do some useless work
		}
	}
	%s() // Call the function to prevent optimization`, funcName, funcName))
	}
	return bloaterCode.String()
}

// Main function that uses the obfuscated variables and functions
func main() {
	rand.Seed(time.Now().UnixNano())

	inputFile := "src\\main.go"  // Input Go source file path
	outputFile := "obf\\main.go" // Output path for obfuscated Go code
	os.Remove(outputFile)

	// Call ObfuscateStrings to obfuscate the strings and function names in the Go file
	if err := ObfuscateStrings(inputFile, outputFile); err != nil {
		fmt.Println("Error obfuscating strings:", err)
		return
	}

	fmt.Printf("Obfuscated code saved to %s\n", outputFile)
}
