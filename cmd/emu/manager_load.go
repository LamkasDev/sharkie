package emu

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"path/filepath"

	"github.com/LamkasDev/sharkie/cmd/asm"
	"github.com/LamkasDev/sharkie/cmd/config"
	"github.com/LamkasDev/sharkie/cmd/elf"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/module"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	"github.com/LamkasDev/sharkie/cmd/linker"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/LamkasDev/sharkie/cmd/patcher"
	"github.com/gookit/color"
)

// LoadModule loads & links module specified by name or absolute path.
func (m *ModuleManager) LoadModule(pathOrName string, force bool) (*elf.Elf, error) {
	// Check if module is loaded already.
	if module := m.GetModule(pathOrName); module != nil {
		return module, nil
	}
	logger.Println()
	GlobalModuleManager.ModulesLock.Lock()
	defer GlobalModuleManager.ModulesLock.Unlock()

	// Guest-initiated loads may arrive while other threads are still native.
	// Park them before enabling GC for file decoding, linking and patching.
	var loadedModule *elf.Elf
	err := asm.WithHostGC(func() error {
		var loadErr error
		loadedModule, loadErr = m.loadModuleLocked(pathOrName, force)
		return loadErr
	})

	return loadedModule, err
}

func (m *ModuleManager) loadModuleLocked(pathOrName string, force bool) (*elf.Elf, error) {
	// Only load the modules.
	loadedModule, err := m._RecursiveLoadModule(pathOrName, force)
	if err != nil {
		return nil, err
	}

	// Link & patch everything now.
	var newlyLinkedModules []*elf.Elf
	for _, module := range m.Modules {
		if module == nil || module.Linked {
			continue
		}
		logger.Printf(
			"Linking module %s from %s...\n",
			color.Blue.Sprint(module.Name),
			color.Blue.Sprint(module.Path),
		)
		if err = linker.GlobalLinker.Link(module); err != nil {
			return nil, err
		}
		if err = patcher.GlobalPatcher.Patch(module); err != nil {
			return nil, err
		}
		module.Linked = true
		newlyLinkedModules = append(newlyLinkedModules, module)
		logger.Println()
	}

	// Attempt to resolve any pending relocations now that new modules have been linked.
	linker.ResolvePendingRelocations(m.Modules)

	// Expand TLS for newly linked modules across existing threads.
	for _, module := range newlyLinkedModules {
		ExpandThreadTLS(module)
	}

	return loadedModule, nil
}

// ErrModuleNotFound means no module file exists for a requested name.
var ErrModuleNotFound = errors.New("could not find module")

// _RecursiveLoadModule loads a module and dependencies without linking.
func (m *ModuleManager) _RecursiveLoadModule(pathOrName string, force bool) (*elf.Elf, error) {
	// Check if module is loaded already.
	if module := m.GetModuleNoLock(pathOrName); module != nil {
		return module, nil
	}

	// Get module path.
	modulePath := m.GetModulePath(pathOrName)
	if modulePath == nil {
		return nil, fmt.Errorf("%w %s", ErrModuleNotFound, pathOrName)
	}

	// Read module binary.
	moduleIndex := uint64(len(m.Modules))
	logger.Printf(
		"Loading module %s from %s...\n",
		color.Green.Sprint(moduleIndex),
		color.Blue.Sprint(*modulePath),
	)
	data, err := config.ReadGameFile(*modulePath)
	if err != nil {
		return nil, err
	}

	// Loads both ELF and SELF formats.
	data, err = elf.DecodeExecutable(data)
	if err != nil {
		return nil, fmt.Errorf("failed to decode %s: %w", *modulePath, err)
	}

	// Parse ELF and append to module list.
	module := elf.NewElf(data)
	module.ModuleIndex = moduleIndex
	module.Path = *modulePath
	dataHash := sha256.Sum256(data)
	module.Hash = hex.EncodeToString(dataHash[:8])
	m.Modules = append(m.Modules, module)

	// We strip any extensions from pathOrName and module name; Sometimes module name and file name don't match.
	// If that happens, we add it separately (seems to be case for versioned libraries and game executables).
	baseName := stripExtension(filepath.Base(pathOrName))
	moduleName := stripExtension(module.Name)
	if moduleName == "" {
		moduleName = baseName
	}
	m.ModulesMap[baseName] = module
	if moduleName != baseName {
		m.ModulesMap[moduleName] = module
	}
	logger.Println()

	// Recursively load dependencies.
	for _, needed := range module.DynamicInfo.Needed {
		// These ones not are available in retail.
		neededName := stripExtension(needed)
		if neededName == "libSceGnmDriver_padebug" || neededName == "libSceDbgAddressSanitizer" ||
			neededName == "libSceDipsw" || neededName == "libSceOttvCapture" {
			continue
		}
		// TODO: these ones stubbed temporarily.
		if neededName == "libSceCamera" || neededName == "libSceVrTracker" {
			continue
		}
		// If the game doesn't explicitly load this module and it's not a boot-time module; skip it.
		if !force && !IsBootModule(neededName) {
			continue
		}
		// Like the console's loader, a missing dependency leaves its imports unresolved instead of failing the load.
		if _, err = m._RecursiveLoadModule(needed, true); err != nil {
			if !errors.Is(err, ErrModuleNotFound) {
				return nil, err
			}
			logger.Printf("%s needs %s, which was not found; its imports stay unresolved.\n",
				color.Blue.Sprint(module.Name),
				color.Yellow.Sprint(needed),
			)
		}
	}

	return module, nil
}

func (m *ModuleManager) IsModuleLoaded(pathOrName string) bool {
	return m.GetModule(pathOrName) != nil
}

func (m *ModuleManager) GetModule(pathOrName string) *elf.Elf {
	GlobalModuleManager.ModulesLock.RLock()
	defer GlobalModuleManager.ModulesLock.RUnlock()
	return m.GetModuleNoLock(pathOrName)
}

func (m *ModuleManager) GetModuleNoLock(pathOrName string) *elf.Elf {
	return m.ModulesMap[stripExtension(filepath.Base(pathOrName))]
}

// RunModuleInitializers recursively executes init functions of modules.
func (m *ModuleManager) RunModuleInitializers(thread *Thread, module *elf.Elf, force, skipOwnInit bool, args ...uintptr) uintptr {
	if module.Initialized {
		return 0
	}
	module.Initialized = true

	for _, needed := range module.DynamicInfo.Needed {
		// These ones not are available in retail.
		neededName := stripExtension(needed)
		if neededName == "libSceGnmDriver_padebug" || neededName == "libSceDbgAddressSanitizer" ||
			neededName == "libSceDipsw" || neededName == "libSceOttvCapture" {
			continue
		}
		// TODO: these ones stubbed temporarily.
		if neededName == "libSceCamera" || neededName == "libSceVrTracker" {
			continue
		}
		// If the game doesn't explicitly load this module and it's not a boot-time module; skip it.
		if !force && !IsBootModule(neededName) {
			continue
		}
		// Game-owned plugins are started by the game with its own arguments.
		dependency := m.ModulesMap[neededName]
		if dependency == nil || (m.IsGameModule(dependency) && !IsBootModule(neededName)) {
			continue
		}
		m.RunModuleInitializers(thread, dependency, true, false)
	}

	if skipOwnInit {
		return 0
	}
	m.CurrentModule = module

	// Call C++ initialization functions.
	var ret uintptr
	for _, funcAddr := range module.DynamicInfo.PreInitArray {
		logger.Printf(
			"Calling %s's %s function at %s (relative=%s)...\n",
			color.Blue.Sprint(module.Name),
			color.Magenta.Sprint("DT_PREINIT_ARRAY"),
			color.Yellow.Sprintf("0x%X", funcAddr),
			color.Yellow.Sprintf("0x%X", uintptr(funcAddr)-module.BaseAddress),
		)
		thread.CallAndWaitFromStub(uintptr(funcAddr), 0)
		logger.Printf(
			"Finished calling %s's %s function at %s...\n\n",
			color.Blue.Sprint(module.Name),
			color.Magenta.Sprint("DT_PREINIT_ARRAY"),
			color.Yellow.Sprintf("0x%X", funcAddr),
		)
	}
	if module.DynamicInfo.InitFunc != nil {
		logger.Printf(
			"Calling %s's %s function at %s (relative=%s)...\n",
			color.Blue.Sprint(module.Name),
			color.Magenta.Sprint("DT_INIT"),
			color.Yellow.Sprintf("0x%X", *module.DynamicInfo.InitFunc),
			color.Yellow.Sprintf("0x%X", uintptr(*module.DynamicInfo.InitFunc)-module.BaseAddress),
		)
		if len(args) > 0 {
			ret = thread.CallAndWaitFromStub(uintptr(*module.DynamicInfo.InitFunc), args...)
		} else {
			ret = thread.CallAndWaitFromStub(uintptr(*module.DynamicInfo.InitFunc), 0)
		}
		logger.Printf(
			"Finished calling %s's %s function at %s... (return=%s)\n\n",
			color.Blue.Sprint(module.Name),
			color.Magenta.Sprint("DT_INIT"),
			color.Yellow.Sprintf("0x%X", *module.DynamicInfo.InitFunc),
			color.Yellow.Sprintf("0x%X", ret),
		)
	}
	for _, funcAddr := range module.DynamicInfo.InitArray {
		logger.Printf(
			"Calling %s's %s function at %s (relative=%s)...\n",
			color.Blue.Sprint(module.Name),
			color.Magenta.Sprint("DT_INIT_ARRAY"),
			color.Yellow.Sprintf("0x%X", funcAddr),
			color.Yellow.Sprintf("0x%X", uintptr(funcAddr)-module.BaseAddress),
		)
		thread.CallAndWaitFromStub(uintptr(funcAddr), 0)
		logger.Printf(
			"Finished calling %s's %s function at %s...\n\n",
			color.Blue.Sprint(module.Name),
			color.Magenta.Sprint("DT_INIT_ARRAY"),
			color.Yellow.Sprintf("0x%X", funcAddr),
		)
	}

	return ret
}

// RunModule runs module specified by name.
func (m *ModuleManager) RunModule(pathOrName string) {
	baseName := stripExtension(filepath.Base(pathOrName))
	module := m.ModulesMap[baseName]
	if module == nil {
		log.Panicf("Module %s is not loaded!\n", pathOrName)
	}

	logger.Printf(
		"Running module %s...\n",
		color.Blue.Sprint(pathOrName),
	)
	m.MainThread = CreateThread("MainThread", StackDefaultSize)
	m.MainThread.Setup()

	m.RunModuleInitializers(m.MainThread, module, false, true)

	m.CurrentModule = module
	m.MainThread.Run(m.CurrentModule)
}
