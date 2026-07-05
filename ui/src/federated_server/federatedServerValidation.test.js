import { validateRequired } from './federatedServerValidation'

describe('federatedServerValidation', () => {
  describe('validateRequired', () => {
    it('should return error if value is empty', () => {
      const validator = validateRequired[0]
      expect(validator('')).not.toBeUndefined()
      expect(validator(null)).not.toBeUndefined()
    })

    it('should return undefined if value is not empty', () => {
      const validator = validateRequired[0]
      expect(validator('test')).toBeUndefined()
    })
  })
})
