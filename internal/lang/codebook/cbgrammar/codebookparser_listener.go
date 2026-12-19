// Generated from Codebook's grammar. Do not edit; regenerate with
// tools/cbgrammar/gen_cbgrammar.py in the Codebook repository.
// CodebookLexer.g4 sha256: 41d8bd026d12ba9cd86d8c7ba3c689973552591e051d0fc1689ba54cf92459a5
// CodebookParser.g4 sha256: 55453b6a4cad13fafa7e62520ab6f83608136228a1cc6bb818231b914913d2da
// gen_cbgrammar.py sha256: 3165f0c87480c46f9386c7119de8a0dfdb78a21009135d97282c1de64480a185
// ANTLR version: 4.13.2

// Code generated from CodebookParser.g4 by ANTLR 4.13.2. DO NOT EDIT.

package cbgrammar // CodebookParser
import "github.com/antlr4-go/antlr/v4"

// CodebookParserListener is a complete listener for a parse tree produced by CodebookParser.
type CodebookParserListener interface {
	antlr.ParseTreeListener

	// EnterCodebook is called when entering the codebook production.
	EnterCodebook(c *CodebookContext)

	// EnterPackage_def is called when entering the package_def production.
	EnterPackage_def(c *Package_defContext)

	// EnterPackage_id is called when entering the package_id production.
	EnterPackage_id(c *Package_idContext)

	// EnterHeader_def is called when entering the header_def production.
	EnterHeader_def(c *Header_defContext)

	// EnterOption_def is called when entering the option_def production.
	EnterOption_def(c *Option_defContext)

	// EnterOption_setting is called when entering the option_setting production.
	EnterOption_setting(c *Option_settingContext)

	// EnterOption_param_def is called when entering the option_param_def production.
	EnterOption_param_def(c *Option_param_defContext)

	// EnterOption_value is called when entering the option_value production.
	EnterOption_value(c *Option_valueContext)

	// EnterImport_def is called when entering the import_def production.
	EnterImport_def(c *Import_defContext)

	// EnterProtocol_header_def is called when entering the protocol_header_def production.
	EnterProtocol_header_def(c *Protocol_header_defContext)

	// EnterResponse_header_def_body is called when entering the response_header_def_body production.
	EnterResponse_header_def_body(c *Response_header_def_bodyContext)

	// EnterProtocol_defs is called when entering the protocol_defs production.
	EnterProtocol_defs(c *Protocol_defsContext)

	// EnterDef is called when entering the def production.
	EnterDef(c *DefContext)

	// EnterProtocol_def is called when entering the protocol_def production.
	EnterProtocol_def(c *Protocol_defContext)

	// EnterThen_response is called when entering the then_response production.
	EnterThen_response(c *Then_responseContext)

	// EnterNext_state_def is called when entering the next_state_def production.
	EnterNext_state_def(c *Next_state_defContext)

	// EnterState_transition_defs is called when entering the state_transition_defs production.
	EnterState_transition_defs(c *State_transition_defsContext)

	// EnterState_transition_def is called when entering the state_transition_def production.
	EnterState_transition_def(c *State_transition_defContext)

	// EnterResponse_body is called when entering the response_body production.
	EnterResponse_body(c *Response_bodyContext)

	// EnterStates is called when entering the states production.
	EnterStates(c *StatesContext)

	// EnterState_name is called when entering the state_name production.
	EnterState_name(c *State_nameContext)

	// EnterResponse_def is called when entering the response_def production.
	EnterResponse_def(c *Response_defContext)

	// EnterParam_list is called when entering the param_list production.
	EnterParam_list(c *Param_listContext)

	// EnterParams is called when entering the params production.
	EnterParams(c *ParamsContext)

	// EnterParam is called when entering the param production.
	EnterParam(c *ParamContext)

	// EnterModify_status is called when entering the modify_status production.
	EnterModify_status(c *Modify_statusContext)

	// EnterError_defs is called when entering the error_defs production.
	EnterError_defs(c *Error_defsContext)

	// EnterType is called when entering the type production.
	EnterType(c *TypeContext)

	// EnterReal_type is called when entering the real_type production.
	EnterReal_type(c *Real_typeContext)

	// EnterSimple_type is called when entering the simple_type production.
	EnterSimple_type(c *Simple_typeContext)

	// EnterNumeric_type is called when entering the numeric_type production.
	EnterNumeric_type(c *Numeric_typeContext)

	// EnterInteger_type_number is called when entering the integer_type_number production.
	EnterInteger_type_number(c *Integer_type_numberContext)

	// EnterFixed_size_number is called when entering the fixed_size_number production.
	EnterFixed_size_number(c *Fixed_size_numberContext)

	// EnterFloat_number is called when entering the float_number production.
	EnterFloat_number(c *Float_numberContext)

	// EnterVariable_size_number is called when entering the variable_size_number production.
	EnterVariable_size_number(c *Variable_size_numberContext)

	// EnterList is called when entering the list production.
	EnterList(c *ListContext)

	// EnterArray is called when entering the array production.
	EnterArray(c *ArrayContext)

	// EnterArray_aliases is called when entering the array_aliases production.
	EnterArray_aliases(c *Array_aliasesContext)

	// EnterOption_type is called when entering the option_type production.
	EnterOption_type(c *Option_typeContext)

	// EnterCustom_type_def is called when entering the custom_type_def production.
	EnterCustom_type_def(c *Custom_type_defContext)

	// EnterRecord_type_def is called when entering the record_type_def production.
	EnterRecord_type_def(c *Record_type_defContext)

	// EnterRecord_def_entry is called when entering the record_def_entry production.
	EnterRecord_def_entry(c *Record_def_entryContext)

	// EnterTemplate_def is called when entering the template_def production.
	EnterTemplate_def(c *Template_defContext)

	// EnterTemplate_params is called when entering the template_params production.
	EnterTemplate_params(c *Template_paramsContext)

	// EnterType_def_list is called when entering the type_def_list production.
	EnterType_def_list(c *Type_def_listContext)

	// EnterType_def is called when entering the type_def production.
	EnterType_def(c *Type_defContext)

	// EnterAttribute_defs is called when entering the attribute_defs production.
	EnterAttribute_defs(c *Attribute_defsContext)

	// EnterDispatch_case_def is called when entering the dispatch_case_def production.
	EnterDispatch_case_def(c *Dispatch_case_defContext)

	// EnterEnum_def is called when entering the enum_def production.
	EnterEnum_def(c *Enum_defContext)

	// EnterEnum_elements is called when entering the enum_elements production.
	EnterEnum_elements(c *Enum_elementsContext)

	// EnterEnum_element is called when entering the enum_element production.
	EnterEnum_element(c *Enum_elementContext)

	// EnterBitfield_def is called when entering the bitfield_def production.
	EnterBitfield_def(c *Bitfield_defContext)

	// EnterBits_elements is called when entering the bits_elements production.
	EnterBits_elements(c *Bits_elementsContext)

	// EnterCmdid is called when entering the cmdid production.
	EnterCmdid(c *CmdidContext)

	// EnterCategory_def is called when entering the category_def production.
	EnterCategory_def(c *Category_defContext)

	// EnterConstant_defs is called when entering the constant_defs production.
	EnterConstant_defs(c *Constant_defsContext)

	// EnterConstant_def is called when entering the constant_def production.
	EnterConstant_def(c *Constant_defContext)

	// EnterExternal_defs is called when entering the external_defs production.
	EnterExternal_defs(c *External_defsContext)

	// EnterExternal_def is called when entering the external_def production.
	EnterExternal_def(c *External_defContext)

	// EnterCode_block_def is called when entering the code_block_def production.
	EnterCode_block_def(c *Code_block_defContext)

	// EnterStateset_defs is called when entering the stateset_defs production.
	EnterStateset_defs(c *Stateset_defsContext)

	// EnterStateset_def is called when entering the stateset_def production.
	EnterStateset_def(c *Stateset_defContext)

	// EnterDefault_param_value is called when entering the default_param_value production.
	EnterDefault_param_value(c *Default_param_valueContext)

	// EnterInteger_literal is called when entering the integer_literal production.
	EnterInteger_literal(c *Integer_literalContext)

	// EnterPure_integer_literal is called when entering the pure_integer_literal production.
	EnterPure_integer_literal(c *Pure_integer_literalContext)

	// EnterFloating_literal is called when entering the floating_literal production.
	EnterFloating_literal(c *Floating_literalContext)

	// EnterBoolean_literal is called when entering the boolean_literal production.
	EnterBoolean_literal(c *Boolean_literalContext)

	// EnterInteger_range is called when entering the integer_range production.
	EnterInteger_range(c *Integer_rangeContext)

	// EnterFloating_range is called when entering the floating_range production.
	EnterFloating_range(c *Floating_rangeContext)

	// EnterInteger_array is called when entering the integer_array production.
	EnterInteger_array(c *Integer_arrayContext)

	// EnterFloating_array is called when entering the floating_array production.
	EnterFloating_array(c *Floating_arrayContext)

	// EnterString_array is called when entering the string_array production.
	EnterString_array(c *String_arrayContext)

	// EnterBoolean_array is called when entering the boolean_array production.
	EnterBoolean_array(c *Boolean_arrayContext)

	// EnterString_or_id is called when entering the string_or_id production.
	EnterString_or_id(c *String_or_idContext)

	// EnterObject_default is called when entering the object_default production.
	EnterObject_default(c *Object_defaultContext)

	// EnterObject_param_default is called when entering the object_param_default production.
	EnterObject_param_default(c *Object_param_defaultContext)

	// EnterDocument_def is called when entering the document_def production.
	EnterDocument_def(c *Document_defContext)

	// EnterDocument_left is called when entering the document_left production.
	EnterDocument_left(c *Document_leftContext)

	// EnterDoc_line is called when entering the doc_line production.
	EnterDoc_line(c *Doc_lineContext)

	// EnterTag is called when entering the tag production.
	EnterTag(c *TagContext)

	// EnterParam_tag_line is called when entering the param_tag_line production.
	EnterParam_tag_line(c *Param_tag_lineContext)

	// EnterDoc_text is called when entering the doc_text production.
	EnterDoc_text(c *Doc_textContext)

	// EnterDoc_text_wo_at is called when entering the doc_text_wo_at production.
	EnterDoc_text_wo_at(c *Doc_text_wo_atContext)

	// EnterIgnorable_document is called when entering the ignorable_document production.
	EnterIgnorable_document(c *Ignorable_documentContext)

	// ExitCodebook is called when exiting the codebook production.
	ExitCodebook(c *CodebookContext)

	// ExitPackage_def is called when exiting the package_def production.
	ExitPackage_def(c *Package_defContext)

	// ExitPackage_id is called when exiting the package_id production.
	ExitPackage_id(c *Package_idContext)

	// ExitHeader_def is called when exiting the header_def production.
	ExitHeader_def(c *Header_defContext)

	// ExitOption_def is called when exiting the option_def production.
	ExitOption_def(c *Option_defContext)

	// ExitOption_setting is called when exiting the option_setting production.
	ExitOption_setting(c *Option_settingContext)

	// ExitOption_param_def is called when exiting the option_param_def production.
	ExitOption_param_def(c *Option_param_defContext)

	// ExitOption_value is called when exiting the option_value production.
	ExitOption_value(c *Option_valueContext)

	// ExitImport_def is called when exiting the import_def production.
	ExitImport_def(c *Import_defContext)

	// ExitProtocol_header_def is called when exiting the protocol_header_def production.
	ExitProtocol_header_def(c *Protocol_header_defContext)

	// ExitResponse_header_def_body is called when exiting the response_header_def_body production.
	ExitResponse_header_def_body(c *Response_header_def_bodyContext)

	// ExitProtocol_defs is called when exiting the protocol_defs production.
	ExitProtocol_defs(c *Protocol_defsContext)

	// ExitDef is called when exiting the def production.
	ExitDef(c *DefContext)

	// ExitProtocol_def is called when exiting the protocol_def production.
	ExitProtocol_def(c *Protocol_defContext)

	// ExitThen_response is called when exiting the then_response production.
	ExitThen_response(c *Then_responseContext)

	// ExitNext_state_def is called when exiting the next_state_def production.
	ExitNext_state_def(c *Next_state_defContext)

	// ExitState_transition_defs is called when exiting the state_transition_defs production.
	ExitState_transition_defs(c *State_transition_defsContext)

	// ExitState_transition_def is called when exiting the state_transition_def production.
	ExitState_transition_def(c *State_transition_defContext)

	// ExitResponse_body is called when exiting the response_body production.
	ExitResponse_body(c *Response_bodyContext)

	// ExitStates is called when exiting the states production.
	ExitStates(c *StatesContext)

	// ExitState_name is called when exiting the state_name production.
	ExitState_name(c *State_nameContext)

	// ExitResponse_def is called when exiting the response_def production.
	ExitResponse_def(c *Response_defContext)

	// ExitParam_list is called when exiting the param_list production.
	ExitParam_list(c *Param_listContext)

	// ExitParams is called when exiting the params production.
	ExitParams(c *ParamsContext)

	// ExitParam is called when exiting the param production.
	ExitParam(c *ParamContext)

	// ExitModify_status is called when exiting the modify_status production.
	ExitModify_status(c *Modify_statusContext)

	// ExitError_defs is called when exiting the error_defs production.
	ExitError_defs(c *Error_defsContext)

	// ExitType is called when exiting the type production.
	ExitType(c *TypeContext)

	// ExitReal_type is called when exiting the real_type production.
	ExitReal_type(c *Real_typeContext)

	// ExitSimple_type is called when exiting the simple_type production.
	ExitSimple_type(c *Simple_typeContext)

	// ExitNumeric_type is called when exiting the numeric_type production.
	ExitNumeric_type(c *Numeric_typeContext)

	// ExitInteger_type_number is called when exiting the integer_type_number production.
	ExitInteger_type_number(c *Integer_type_numberContext)

	// ExitFixed_size_number is called when exiting the fixed_size_number production.
	ExitFixed_size_number(c *Fixed_size_numberContext)

	// ExitFloat_number is called when exiting the float_number production.
	ExitFloat_number(c *Float_numberContext)

	// ExitVariable_size_number is called when exiting the variable_size_number production.
	ExitVariable_size_number(c *Variable_size_numberContext)

	// ExitList is called when exiting the list production.
	ExitList(c *ListContext)

	// ExitArray is called when exiting the array production.
	ExitArray(c *ArrayContext)

	// ExitArray_aliases is called when exiting the array_aliases production.
	ExitArray_aliases(c *Array_aliasesContext)

	// ExitOption_type is called when exiting the option_type production.
	ExitOption_type(c *Option_typeContext)

	// ExitCustom_type_def is called when exiting the custom_type_def production.
	ExitCustom_type_def(c *Custom_type_defContext)

	// ExitRecord_type_def is called when exiting the record_type_def production.
	ExitRecord_type_def(c *Record_type_defContext)

	// ExitRecord_def_entry is called when exiting the record_def_entry production.
	ExitRecord_def_entry(c *Record_def_entryContext)

	// ExitTemplate_def is called when exiting the template_def production.
	ExitTemplate_def(c *Template_defContext)

	// ExitTemplate_params is called when exiting the template_params production.
	ExitTemplate_params(c *Template_paramsContext)

	// ExitType_def_list is called when exiting the type_def_list production.
	ExitType_def_list(c *Type_def_listContext)

	// ExitType_def is called when exiting the type_def production.
	ExitType_def(c *Type_defContext)

	// ExitAttribute_defs is called when exiting the attribute_defs production.
	ExitAttribute_defs(c *Attribute_defsContext)

	// ExitDispatch_case_def is called when exiting the dispatch_case_def production.
	ExitDispatch_case_def(c *Dispatch_case_defContext)

	// ExitEnum_def is called when exiting the enum_def production.
	ExitEnum_def(c *Enum_defContext)

	// ExitEnum_elements is called when exiting the enum_elements production.
	ExitEnum_elements(c *Enum_elementsContext)

	// ExitEnum_element is called when exiting the enum_element production.
	ExitEnum_element(c *Enum_elementContext)

	// ExitBitfield_def is called when exiting the bitfield_def production.
	ExitBitfield_def(c *Bitfield_defContext)

	// ExitBits_elements is called when exiting the bits_elements production.
	ExitBits_elements(c *Bits_elementsContext)

	// ExitCmdid is called when exiting the cmdid production.
	ExitCmdid(c *CmdidContext)

	// ExitCategory_def is called when exiting the category_def production.
	ExitCategory_def(c *Category_defContext)

	// ExitConstant_defs is called when exiting the constant_defs production.
	ExitConstant_defs(c *Constant_defsContext)

	// ExitConstant_def is called when exiting the constant_def production.
	ExitConstant_def(c *Constant_defContext)

	// ExitExternal_defs is called when exiting the external_defs production.
	ExitExternal_defs(c *External_defsContext)

	// ExitExternal_def is called when exiting the external_def production.
	ExitExternal_def(c *External_defContext)

	// ExitCode_block_def is called when exiting the code_block_def production.
	ExitCode_block_def(c *Code_block_defContext)

	// ExitStateset_defs is called when exiting the stateset_defs production.
	ExitStateset_defs(c *Stateset_defsContext)

	// ExitStateset_def is called when exiting the stateset_def production.
	ExitStateset_def(c *Stateset_defContext)

	// ExitDefault_param_value is called when exiting the default_param_value production.
	ExitDefault_param_value(c *Default_param_valueContext)

	// ExitInteger_literal is called when exiting the integer_literal production.
	ExitInteger_literal(c *Integer_literalContext)

	// ExitPure_integer_literal is called when exiting the pure_integer_literal production.
	ExitPure_integer_literal(c *Pure_integer_literalContext)

	// ExitFloating_literal is called when exiting the floating_literal production.
	ExitFloating_literal(c *Floating_literalContext)

	// ExitBoolean_literal is called when exiting the boolean_literal production.
	ExitBoolean_literal(c *Boolean_literalContext)

	// ExitInteger_range is called when exiting the integer_range production.
	ExitInteger_range(c *Integer_rangeContext)

	// ExitFloating_range is called when exiting the floating_range production.
	ExitFloating_range(c *Floating_rangeContext)

	// ExitInteger_array is called when exiting the integer_array production.
	ExitInteger_array(c *Integer_arrayContext)

	// ExitFloating_array is called when exiting the floating_array production.
	ExitFloating_array(c *Floating_arrayContext)

	// ExitString_array is called when exiting the string_array production.
	ExitString_array(c *String_arrayContext)

	// ExitBoolean_array is called when exiting the boolean_array production.
	ExitBoolean_array(c *Boolean_arrayContext)

	// ExitString_or_id is called when exiting the string_or_id production.
	ExitString_or_id(c *String_or_idContext)

	// ExitObject_default is called when exiting the object_default production.
	ExitObject_default(c *Object_defaultContext)

	// ExitObject_param_default is called when exiting the object_param_default production.
	ExitObject_param_default(c *Object_param_defaultContext)

	// ExitDocument_def is called when exiting the document_def production.
	ExitDocument_def(c *Document_defContext)

	// ExitDocument_left is called when exiting the document_left production.
	ExitDocument_left(c *Document_leftContext)

	// ExitDoc_line is called when exiting the doc_line production.
	ExitDoc_line(c *Doc_lineContext)

	// ExitTag is called when exiting the tag production.
	ExitTag(c *TagContext)

	// ExitParam_tag_line is called when exiting the param_tag_line production.
	ExitParam_tag_line(c *Param_tag_lineContext)

	// ExitDoc_text is called when exiting the doc_text production.
	ExitDoc_text(c *Doc_textContext)

	// ExitDoc_text_wo_at is called when exiting the doc_text_wo_at production.
	ExitDoc_text_wo_at(c *Doc_text_wo_atContext)

	// ExitIgnorable_document is called when exiting the ignorable_document production.
	ExitIgnorable_document(c *Ignorable_documentContext)
}
