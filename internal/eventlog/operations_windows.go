package eventlog

import (
	"fmt"

	"github.com/amorphobia/backrun/internal/i18n"
)

func operationText(operation string, t *i18n.Messages) string {
	switch operation {
	case "read-tasks":
		return t.EventGUIReadTasks
	case "show-warnings":
		return t.EventGUIWarnings
	case "check":
		return t.EventGUICheck
	case "repair":
		return t.EventGUIRepair
	case "rebind":
		return t.EventGUIRebind
	case "confirm":
		return t.EventGUIConfirm
	case "choose-import":
		return t.EventGUIChooseImport
	case "read-import":
		return t.EventGUIReadImport
	case "choose-export":
		return t.EventGUIChooseExport
	case "export":
		return t.EventGUIExport
	case "validate":
		return t.EventGUIValidate
	case "save":
		return t.EventGUISave
	case "open-output":
		return t.EventGUIOpenOutput
	case "choose-path":
		return t.EventGUIChoosePath
	case "remove":
		return t.EventGUIRemove
	case "start":
		return t.EventGUIStart
	case "stop":
		return t.EventGUIStop
	case "force-stop":
		return t.EventGUIForceStop
	case "restart":
		return t.EventGUIRestart
	}
	return ""
}

func stageText(id uint32, stage string, t *i18n.Messages) string {
	switch id {
	case Config:
		switch stage {
		case "config":
			return t.EventStageConfig
		case "environment":
			return t.EventStageEnvironment
		case "retry-permit":
			return t.EventStagePermit
		case "executable":
			return t.EventStageExecutable
		case "arguments":
			return t.EventStageArguments
		case "directory":
			return t.EventStageDirectory
		}
	case Process:
		switch stage {
		case "wait":
			return t.EventStageWait
		case "WaitForSingleObject", "GetExitCodeProcess", "InitializeProcThreadAttributeList",
			"CreateProcessW", "ResumeThread":
			return stage
		}
	case Job:
		switch stage {
		case "verify-job":
			return t.EventStageVerifyJob
		case "terminate-job":
			return t.EventStageTerminateJob
		case "wait-job":
			return t.EventStageWaitJob
		case "CreateJobObjectW", "SetInformationJobObject", "UpdateProcThreadAttribute(JOB_LIST)",
			"QueryInformationJobObject":
			return stage
		}
	case LogWrite, LogRotate, LogCleanup:
		if stage != "stdout" && stage != "stderr" {
			return ""
		}
		switch id {
		case LogWrite:
			return fmt.Sprintf(t.EventStageLogWrite, stage)
		case LogRotate:
			return fmt.Sprintf(t.EventStageLogRotate, stage)
		case LogCleanup:
			return fmt.Sprintf(t.EventStageLogCleanup, stage)
		}
	case Stream:
		switch stage {
		case "stdin":
			return t.EventStageOpenInput
		case "stdout":
			return t.EventStageOpenOutput
		case "stderr":
			return t.EventStageOpenError
		case "UpdateProcThreadAttribute(HANDLE_LIST)":
			return stage
		}
	}
	return ""
}
